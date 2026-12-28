package search

// This file turns the rights of a user into rules for a search.

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

// visibilityPolicy says what a global search may show. Artemis has calculated
// the rights, and Pyris applies them.
type visibilityPolicy struct {
	baseURL string
	// now is the moment for release dates. Artemis can set it, so that both use
	// the same clock.
	now time.Time
	// unrestricted is true for administrators, who also see what is not
	// released.
	unrestricted bool
	// staffCourses are the courses in which the user may see units that are not
	// released.
	staffCourses map[int]bool
	// allowedCourses are the only courses to search. Nil means all courses, an
	// empty list means none.
	allowedCourses []int
	// excludedCourses are never searched.
	excludedCourses []int
}

// newVisibilityPolicy builds the policy for a request. included and excluded
// are the choice of the user, access contains the rights. A course outside of
// the rights is dropped from the choice.
//
// Without access, the choice alone decides. Artemis versions that do not send
// rights have already limited the choice.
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

// setOf returns a set of the numbers.
func setOf(values []int) map[int]bool {
	set := make(map[int]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

// permitsNoCourse reports whether nothing can be found. The search is skipped
// then, before a model is called.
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

// permitsUnit reports whether the user may see a unit at this moment. Hidden
// slides are checked separately, because they are hidden from everybody.
func (p visibilityPolicy) permitsUnit(unit vector.Hit, key material.UnitKey) bool {
	return key.BaseURL == p.baseURL && (p.unrestricted || p.staffCourses[key.CourseID] || material.UnitReleased(unit, p.now))
}
