package tutor

import "github.com/ls1intum/Pyris/internal/callback"

type recordingReporter struct {
	updates   []callback.Fields
	progress  []callback.Fields
	commands  []callback.Fields
	drafts    []string
	raw       string
	current   string
	reset     int
	commandOK bool
	update    func(callback.Fields) bool
}

func (r *recordingReporter) Update(fields callback.Fields) bool {
	r.updates = append(r.updates, fields)
	if r.update != nil {
		return r.update(fields)
	}
	return true
}

func (r *recordingReporter) Progress(fields callback.Fields) {
	r.progress = append(r.progress, fields)
}

func (r *recordingReporter) Delta(text string, clean func(string) string) {
	r.raw += text
	if draft := clean(r.raw); draft != r.current {
		r.current = draft
		r.drafts = append(r.drafts, draft)
	}
}

func (r *recordingReporter) ResetDelta() { r.raw, r.current = "", ""; r.reset++ }

func (r *recordingReporter) Flush() {}

func (r *recordingReporter) Command(command callback.Fields) (bool, error) {
	r.commands = append(r.commands, command)
	return r.commandOK, nil
}

func (r *recordingReporter) final() callback.Fields {
	for _, fields := range r.updates {
		if fields["final"] == true {
			return fields
		}
	}
	return nil
}
