// Package llm sends requests to model providers and translates between their
// protocols.
//
// The rest of Pyris names a [Role] and gets an answer in one form, no matter
// whether the model behind the role is served by OpenAI, Azure, Ollama, Cohere
// or a server of the university. The package builds the request for that
// provider, repeats it when that makes sense, reads the reply and counts the
// tokens.
//
// It does not contain prompts and does not decide what to do with an answer. It
// also does not run tools: a [ChatResult] only says which tools the model wants
// to call. That is the task of internal/tutor/agent.
//
// # How a call flows
//
// A [Client] offers one method for each kind of model:
//
//   - [Client.Chat] for text, with tools, images, streaming and structured
//     output
//   - [Client.Embed] for vectors
//   - [Client.Rerank] for sorting texts by relevance to a query
//   - [Client.Transcribe] for audio
//
// Each method resolves the role to a [Model], builds a [providerRequest] and
// gives it to [Client.send]. send repeats failed attempts and calls
// [Client.attempt], which cancels an attempt when the provider falls silent.
// [Client.exchangeOnce] does the HTTP exchange.
//
// A chat request has three forms, one for each protocol: [chatParameters]
// builds the first two (Chat Completions and Responses), [ollamaParameters] the
// third. The replies are read by [completion.answer], [responseOutput.answer]
// and [readOllama], or by [readStream] when the text arrives in parts. All of
// them return a [providerAnswer].
//
// # Rules for errors
//
// Providers sometimes repeat the prompt or the key in an error. Nothing from a
// reply is therefore copied into an error, except the names in [errorReason].
//
// The packages search, ingest and tutor call this package. It uses config for
// the models, telemetry to record each call and watchdog to notice a blocked
// transport.
package llm
