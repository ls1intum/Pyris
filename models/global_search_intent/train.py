#!/usr/bin/env python3
"""Train the global search classifier offline and export the Go inference inputs."""

import json
from pathlib import Path
from tempfile import TemporaryDirectory

import pandas as pd
import torch
from datasets import Dataset
from onnxruntime.quantization import QuantType, quantize_dynamic
from setfit import SetFitModel, Trainer, TrainingArguments
from sklearn.metrics import accuracy_score
from sklearn.model_selection import train_test_split

HERE = Path(__file__).resolve().parent
BASE_MODEL = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"
# Keep the tokenizer revision in the Dockerfile and the training base in sync.
REVISION = "e8f8c211226b894fcb81acc59f3b34ba3efd5f42"  # pragma: allowlist secret


class Encoder(torch.nn.Module):
    """Export token embeddings. Pyris applies pooling and the binary head."""

    def __init__(self, backbone):
        super().__init__()
        self.backbone = backbone

    def forward(self, input_ids, attention_mask, token_type_ids):
        return self.backbone(
            input_ids=input_ids,
            attention_mask=attention_mask,
            token_type_ids=token_type_ids,
        ).last_hidden_state


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def export(backbone, head, directory):
    if head.classes_.tolist() != [0, 1] or head.coef_.shape != (
        1,
        backbone.config.hidden_size,
    ):
        raise ValueError("Expected a binary logistic classifier matching the encoder")

    directory.mkdir(parents=True, exist_ok=True)
    # A query always has one sequence. Keep its length dynamic up to the
    # truncation limit used by the Rust tokenizer in the Go service.
    ids = torch.ones((1, 8), dtype=torch.long)
    sequence = torch.export.Dim("sequence", min=1, max=128)
    with TemporaryDirectory() as temp:
        raw = Path(temp) / "encoder.onnx"
        torch.onnx.export(
            Encoder(backbone.cpu()).eval(),
            (ids, torch.ones_like(ids), torch.zeros_like(ids)),
            raw,
            input_names=["input_ids", "attention_mask", "token_type_ids"],
            output_names=["last_hidden_state"],
            dynamic_shapes=({1: sequence}, {1: sequence}, {1: sequence}),
            dynamo=True,
            external_data=False,
        )
        quantize_dynamic(
            raw,
            directory / "model_quantized.onnx",
            weight_type=QuantType.QInt8,
            per_channel=False,
        )
    write_json(
        directory / "model_head.json",
        {
            "classes": head.classes_.tolist(),
            "coefficients": head.coef_[0].tolist(),
            "intercept": float(head.intercept_[0]),
        },
    )
    write_json(
        directory / "pooling_config.json",
        {
            "word_embedding_dimension": backbone.config.hidden_size,
            "pooling_mode_mean_tokens": True,
            "pooling_mode_cls_token": False,
        },
    )


def main():
    df = pd.read_csv(HERE / "training_data.csv")
    df["label"] = (df["Intent"] == "trigger_ai").astype(int)
    n_trigger = df["label"].sum()
    n_skip = (df["label"] == 0).sum()
    print(f"  Total rows   : {len(df)}")
    print(f"  trigger_ai   : {n_trigger}")
    print(f"  skip_ai      : {n_skip}")

    # Stratified split first so the eval set is representative of the full distribution.
    # Then balance only the training portion by capping to the minority class size.
    df_train_raw, df_eval = train_test_split(
        df, test_size=0.15, stratify=df["label"], random_state=42
    )
    minority_size = df_train_raw["label"].value_counts().min()
    df_train = pd.concat(
        [
            df_train_raw[df_train_raw["label"] == cls].sample(
                n=minority_size, random_state=42
            )
            for cls in df_train_raw["label"].unique()
        ]
    ).reset_index(drop=True)
    eval_trigger = df_eval["label"].sum()
    eval_skip = (df_eval["label"] == 0).sum()
    print(f"  Training on  : {len(df_train)} rows ({minority_size} per class)")
    print(f"  Evaluating on: {len(df_eval)} rows")
    print(f"    trigger_ai : {eval_trigger}")
    print(f"    skip_ai    : {eval_skip}\n")

    train_dataset = Dataset.from_pandas(
        df_train[["Query", "label"]].rename(columns={"Query": "text"})
    )
    eval_dataset = Dataset.from_pandas(
        df_eval[["Query", "label"]].rename(columns={"Query": "text"})
    )

    print("Training SetFit model")
    model = SetFitModel.from_pretrained(
        BASE_MODEL,
        revision=REVISION,
    )

    training_args = TrainingArguments(
        batch_size=32,
        num_epochs=1,
        num_iterations=20,
        eval_strategy="no",
        save_strategy="no",
    )

    trainer = Trainer(
        model=model,
        args=training_args,
        train_dataset=train_dataset,
        eval_dataset=eval_dataset,
        metric=accuracy_score,
        column_mapping={"text": "text", "label": "label"},
    )

    trainer.train()
    metrics = trainer.evaluate()
    print(f"Evaluation: {metrics}")
    output = HERE / "onnx"
    export(model.model_body[0].auto_model, model.model_head, output)
    write_json(
        output / "meta.json",
        {
            "base_model": BASE_MODEL,
            "task": "binary_classification",
            "labels": {"0": "skip_ai", "1": "trigger_ai"},
            "quantization": "dynamic INT8",
            "onnx_file": "model_quantized.onnx",
            "eval_metrics": {k: float(v) for k, v in metrics.items()},
        },
    )
    print(f"Exported inference files to {output}")


if __name__ == "__main__":
    main()
