package courseindex

// This file describes the replacement of rows.

import "github.com/ls1intum/Pyris/internal/vector"

// ObjectIDs returns the IDs of the objects.
func ObjectIDs(objects []vector.Object) []string {
	ids := make([]string, len(objects))
	for i, object := range objects {
		ids[i] = object.ID
	}
	return ids
}

// Replacement describes how the rows of an owner in one collection change. A
// step of an ingestion prepares it, and package ingest writes it.
type Replacement struct {
	// Stored are the rows that exist now.
	Stored []vector.Hit
	// Prepared are the new rows. It is empty if Replaced is false.
	Prepared []vector.Object
	// Replaced is true if Prepared takes the place of Stored. With no prepared
	// rows, everything is removed.
	Replaced bool
}

// Current returns the rows as they will be after the replacement. The next step
// works with them.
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
