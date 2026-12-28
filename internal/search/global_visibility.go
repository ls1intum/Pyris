package search

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

type visibilityPolicy struct {
	baseURL      string
	now          time.Time
	unrestricted bool
	staff        map[int]bool
	allowed      []int
	excluded     []int
}

func newVisibility(baseURL string, access *api.AccessContext, included, excluded *[]int) (visibilityPolicy, error) {
	if strings.TrimSpace(baseURL) == "" {
		return visibilityPolicy{}, errors.New("artemisBaseUrl must not be blank")
	}
	p := visibilityPolicy{baseURL: baseURL, now: time.Now(), excluded: api.Value(excluded)}
	if included != nil {
		p.allowed = slices.Clone(*included)
		if p.allowed == nil {
			p.allowed = []int{}
		}
	}
	if access == nil {
		return p, nil
	}
	if access.Now != nil {
		p.now = *access.Now
	}
	p.unrestricted = api.Value(access.Unrestricted)
	p.staff = intSet(api.Value(access.StaffCourseIds))
	if !p.unrestricted {
		permitted := api.Value(access.CourseIds)
		p.allowed = make([]int, 0)
		if included == nil {
			p.allowed = append(p.allowed, permitted...)
		} else {
			permittedSet := intSet(permitted)
			for _, id := range *included {
				if permittedSet[id] {
					p.allowed = append(p.allowed, id)
				}
			}
		}
	}
	return p, nil
}

func intSet(values []int) map[int]bool {
	set := make(map[int]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func (p visibilityPolicy) noCourses() bool {
	if p.allowed == nil {
		return false
	}
	excluded := intSet(p.excluded)
	for _, id := range p.allowed {
		if !excluded[id] {
			return false
		}
	}
	return true
}

func (p visibilityPolicy) permitsRelease(unit vector.Hit, key material.UnitKey) bool {
	return key.BaseURL == p.baseURL && (p.unrestricted || p.staff[key.CourseID] || material.UnitReleased(unit, p.now))
}
