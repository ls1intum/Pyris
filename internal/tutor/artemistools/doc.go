// Package artemistools contains the tools that show the model what Artemis has
// sent with a request: the course, the exercise, the submission and the files
// of the student.
//
// Every function returns an [agent.Tool]. A tool can only read the data that
// was given to it, so the model cannot ask for another student or another
// course. The names and descriptions are part of the prompts.
//
// The pipelines in tutor choose the tools that fit their request. Tools that
// search the course content are in materialtools.
package artemistools
