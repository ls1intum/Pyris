package tutortest

import "github.com/ls1intum/Pyris/internal/callback"

type Reporter struct {
	Updates        []callback.Fields
	Frames         []callback.Fields
	Commands       []callback.Fields
	Drafts         []string
	raw            string
	Draft          string
	Resets         int
	AcceptCommands bool
	OnUpdate       func(callback.Fields) bool
}

func (r *Reporter) Update(fields callback.Fields) bool {
	r.Updates = append(r.Updates, fields)
	if r.OnUpdate != nil {
		return r.OnUpdate(fields)
	}
	return true
}

func (r *Reporter) Progress(fields callback.Fields) {
	r.Frames = append(r.Frames, fields)
}

func (r *Reporter) AppendDraft(text string, clean func(string) string) {
	r.raw += text
	if draft := clean(r.raw); draft != r.Draft {
		r.Draft = draft
		r.Drafts = append(r.Drafts, draft)
	}
}

func (r *Reporter) ResetDraft() { r.raw, r.Draft = "", ""; r.Resets++ }

func (r *Reporter) Flush() {}

func (r *Reporter) SendCommand(command callback.Fields) (bool, error) {
	r.Commands = append(r.Commands, command)
	return r.AcceptCommands, nil
}

func (r *Reporter) Final() callback.Fields {
	for _, fields := range r.Updates {
		if fields["final"] == true {
			return fields
		}
	}
	return nil
}
