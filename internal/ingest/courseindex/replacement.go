package courseindex

import "github.com/ls1intum/Pyris/internal/vector"

func ObjectIDs(objects []vector.Object) []string {
	ids := make([]string, len(objects))
	for i, object := range objects {
		ids[i] = object.ID
	}
	return ids
}

type Replacement struct {
	Stored   []vector.Hit
	Prepared []vector.Object
	Replaced bool
}

func (r Replacement) Current() []vector.Hit {
	if !r.Replaced {
		return r.Stored
	}
	rows := make([]vector.Hit, len(r.Prepared))
	for i, object := range r.Prepared {
		rows[i] = vector.Hit{ID: object.ID, Properties: object.Properties}
	}
	return rows
}
