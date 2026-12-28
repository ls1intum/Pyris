package ingest

import "github.com/ls1intum/Pyris/internal/vector"

func objectIDs(objects []vector.Object) []string {
	ids := make([]string, len(objects))
	for i, object := range objects {
		ids[i] = object.ID
	}
	return ids
}

type sourcePlan struct {
	old      []vector.Hit
	objects  []vector.Object
	replaced bool
}

func (p sourcePlan) inputs() []vector.Hit {
	if !p.replaced {
		return p.old
	}
	rows := make([]vector.Hit, len(p.objects))
	for i, object := range p.objects {
		rows[i] = vector.Hit{ID: object.ID, Properties: object.Properties}
	}
	return rows
}
