// Package confidence estimates how likely it is that an answer is right.
//
// The autonomous tutor writes answers that nobody has checked. Artemis decides
// with this value whether an answer is published, shown to a tutor first, or
// dropped.
//
// There are two ways to get the value. [FromLogprobs] calculates it from the
// probabilities of the words, if the provider returns them. It follows Xu et
// al., "Logprobs Know Uncertainty: Fighting LLM Hallucinations" (FSE 2025).
// Otherwise the model is asked for a value, and [FromAnswer] separates it from
// the answer. [IsLargeModel] selects the prompt for this.
//
// A value of 0 means that nothing is known, so such an answer is not published
// without a tutor. The package calls no model. Only the packages discussion and
// struggle use it.
package confidence
