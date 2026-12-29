"""Generate prediction fixtures inside the pinned, offline Python reference image."""

import csv
import json
import time
from pathlib import Path

from iris.pipeline.shared.global_search_intent_classifier import (
    _IntentClassifier,
    _model_dir,
)


# Capture the classifier inputs and score during the original inference.
# Calling the tokenizer again could hide a change to the original call.
class Recorder:
    def __init__(self, model):
        self.tokenize = model._tokenizer
        self.head = model._head
        model._tokenizer = self
        model._head = self

    def __call__(self, *args, **kwargs):
        self.encoding = self.tokenize(*args, **kwargs)
        return self.encoding

    def predict(self, features):
        self.logit = float(self.head.decision_function(features)[0])
        return self.head.predict(features)


model = _IntentClassifier(_model_dir())
record = Recorder(model)
queries = [
    "",
    "Lecture 4",
    "explain recursion",
    "TUTORIUM 3",
    "was ist ein Deadlock",
    "Hilfe: Größenänderung",
    "❓Ｃａｆｅ́?",
    "你好，什么是递归？",
    "hello\x00world",
    "<s>heute <mask> </s>",
    "recursion " * 200,
]
with open("/training_data.csv", encoding="utf-8", newline="") as dataset:
    queries.extend(row["Query"] for row in csv.DictReader(dataset))


def predict(query):
    intent = model.classify(query).value
    return {
        "query": query,
        "input_ids": record.encoding["input_ids"][0].tolist(),
        "attention_mask": record.encoding["attention_mask"][0].tolist(),
        "intent": intent,
        "logit": record.logit,
    }


start = time.perf_counter()
rows = [predict(q) for q in queries]
Path("/predictions/intent.json").write_text(
    json.dumps({"rows": rows, "seconds": time.perf_counter() - start}), encoding="utf-8"
)
