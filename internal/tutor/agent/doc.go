// Package agent lets a language model work with tools until it has an answer.
//
// All pipelines in tutor use it. A pipeline creates a [Run], prepares the
// messages and the tools, and calls [Run.RunTools]:
//
//   - The model answers, or it asks for one or more tools.
//   - The arguments of each call are checked. Then the tool runs, and its
//     result becomes a new message.
//   - The model is asked again, up to 15 times. After that, it has to answer
//     without tools.
//
// The main types are:
//
//   - [Run]: what one request needs everywhere: the clients, the settings, the
//     callbacks and the usage
//   - [Clients]: the access to the models and to the course content, shared by
//     all runs
//   - [Tool]: a function that the model can call
//   - [ActivityTracker]: the list of tool calls that a student sees
//   - [OutputBudget]: a limit for the results of the tools
//
// The package does not contain any tool and does not know what the answer is
// for. The tools are in artemistools and materialtools, and the pipelines add
// their own. It uses llm, callback, search/material and modeltext.
package agent
