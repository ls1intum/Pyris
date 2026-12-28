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
	baseURL         string
	now             time.Time
	unrestricted    bool
	staffCourses    map[int]bool
	allowedCourses  []int
	excludedCourses []int
}

func newVisibilityPolicy(baseURL string, access *api.AccessContext, included, excluded *[]int) (visibilityPolicy, error) {
	if strings.TrimSpace(baseURL) == "" {
		return visibilityPolicy{}, errors.New("artemisBaseUrl must not be blank")
	}
	policy := visibilityPolicy{baseURL: baseURL, now: time.Now(), excludedCourses: api.Value(excluded)}
	if included != nil {
		policy.allowedCourses = slices.Clone(*included)
		if policy.allowedCourses == nil {
			policy.allowedCourses = []int{}
		}
	}
	if access == nil {
		return policy, nil
	}
	if access.Now != nil {
		policy.now = *access.Now
	}
	policy.unrestricted = api.Value(access.Unrestricted)
	policy.staffCourses = setOf(api.Value(access.StaffCourseIds))
	if !policy.unrestricted {
		permitted := api.Value(access.CourseIds)
		policy.allowedCourses = make([]int, 0)
		if included == nil {
			policy.allowedCourses = append(policy.allowedCourses, permitted...)
		} else {
			permittedSet := setOf(permitted)
			for _, id := range *included {
				if permittedSet[id] {
					policy.allowedCourses = append(policy.allowedCourses, id)
				}
			}
		}
	}
	return policy, nil
}

func setOf(values []int) map[int]bool {
	set := make(map[int]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

func (p visibilityPolicy) permitsNoCourse() bool {
	if p.allowedCourses == nil {
		return false
	}
	excluded := setOf(p.excludedCourses)
	for _, id := range p.allowedCourses {
		if !excluded[id] {
			return false
		}
	}
	return true
}

func (p visibilityPolicy) permitsUnit(unit vector.Hit, key material.UnitKey) bool {
	return key.BaseURL == p.baseURL && (p.unrestricted || p.staffCourses[key.CourseID] || material.UnitReleased(unit, p.now))
}
