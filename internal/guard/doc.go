// Package guard keeps a panic inside the run that caused it.
//
// Go ends the whole process when a goroutine panics without its own recover.
// One unexpected document in a helper goroutine would then also end every open
// chat. A goroutine that works for a request is therefore started with this
// package, or it does its work inside [Call].
//
// It is not responsible for ordinary errors, for retries or for deciding what a
// user sees. It only turns a panic into an error and writes the stack to the
// log.
//
// # Which function to use
//
//   - [Call] for work that returns a value and an error
//   - [Do] for work without a result
//   - [Group] for parallel work that has to stop when one part fails
//   - [WaitGroup] for parallel work whose parts are independent of each other
//
// The packages that do parallel work for a request use it. It imports nothing
// from this module.
package guard
