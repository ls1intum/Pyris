// Package config reads the settings of Pyris and decides which features can run
// with them.
//
// There are two YAML files. The application file (APPLICATION_YML_PATH)
// contains the settings of the service and assigns models to roles. The model
// file (LLM_CONFIG_PATH) describes each model: provider, address, credentials,
// capabilities and prices. Both are read once at startup, a change needs a
// restart.
//
// The package checks that the settings are complete and fit together. It makes
// no network request, so it cannot know whether a provider accepts a key. It
// also does not call models, see internal/llm.
//
// # From a feature to a model
//
// A feature such as [FeatureChat] is what Artemis asks for. It is implemented
// by one pipeline, for example "chat_pipeline". A pipeline has variants, which
// the user or the instructor can select, for example "default" and "advanced".
// Each variant assigns a model to every role, for example "chat" or
// "embedding". A role can have two models, one for the selection "cloud" and
// one for "local". [Config.ResolveModel] follows this path and returns the
// [Model].
//
// # Main types
//
//   - [Config] is the result of [Load]. Nothing changes it after startup, so
//     all goroutines may read it.
//   - [Model] is one entry of the model file.
//   - [APIKey] is the key of an Artemis installation and the addresses it may
//     use.
//   - [FeatureRegistry] is the result of [Config.CheckFeatures]. It answers
//     which variants exist and refuses a request that cannot run.
//
// The commands and the packages ingest, llm, search, server, telemetry, vector
// and worker use it. The pipelines in tutor do not import it: llm gives them the
// model for a role. The package itself only uses internal/api.
package config
