// Package authoring helps instructors while they write the material of a
// course.
//
// [Service] has three pipelines:
//
//   - Rewrite improves a problem statement or an FAQ and compares an FAQ with
//     the existing ones.
//   - ExtractCompetencies suggests competencies for the description of a
//     course.
//   - FindInconsistencies compares the problem statement of an exercise with
//     its template and its solution.
//
// None of them uses tools. Each one sends one or more prompts and returns the
// fields of the last callback. The instructor sees the result and decides about
// it, so small mistakes in its form are accepted.
package authoring
