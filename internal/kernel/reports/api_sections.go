// SPDX-License-Identifier: MIT

package reports

// Section names a part of Page that can be loaded separately when it comes near the screen.
type Section string

const (
	// SectionSummary holds the headline answer, flow, shares, checks, basis, filters and saved views.
	SectionSummary Section = "summary"
	// SectionReasons holds Went, Came and Findings.
	SectionReasons Section = "reasons"
	// SectionChart holds Steps, StepKind, KeptIn, Finished and Rhythm.
	SectionChart Section = "chart"
)
