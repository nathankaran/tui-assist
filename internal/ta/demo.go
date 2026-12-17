package ta

import "time"

// DemoSemesters builds a realistic Ontario / YRDSB TeachAssist demo dataset
// anchored around `now` so the active semester progress bar shows ~67% complete.
// Includes open courses, a closed-cached course (SPH4U1) with preserved grades,
// and two archived past semesters.
func DemoSemesters(now time.Time) []Semester {
	if now.IsZero() {
		now = time.Now()
	}

	// 96 days elapsed out of 144 total (~66.7% complete).
	currentStart := toUTCDate(now.AddDate(0, 0, -96))
	currentEnd := toUTCDate(now.AddDate(0, 0, 48))
	syncedAt := now.Add(-14 * time.Minute)
	closedSyncedAt := now.Add(-(3*24*time.Hour + 2*time.Hour))

	currentSemID := "demo-current-s1"
	prevSem2ID := "demo-prev-s2"
	prevSem1ID := "demo-prev-s1"

	currentSemester := Semester{
		ID:         currentSemID,
		Label:      "2026–2027 Semester 1",
		StartDate:  timePtr(currentStart),
		EndDate:    timePtr(currentEnd),
		IsArchived: false,
		Courses: []Course{
			{
				ID:            currentSemID + "::MHF4U1-02::1",
				SemesterID:    currentSemID,
				Code:          "MHF4U1-02",
				Name:          "Advanced Functions",
				SubjectID:     "90101",
				Block:         "1",
				Room:          "214",
				StartDate:     timePtr(currentStart),
				EndDate:       timePtr(currentEnd),
				CurrentMark:   floatPtr(88.4),
				MidtermMark:   floatPtr(86.0),
				Status:        StatusOpen,
				LastSyncedAt:  timePtr(syncedAt),
				LastMarkDelta: floatPtr(1.2),
				CategoryWeights: []CategoryWeight{
					{Category: CategoryK, CourseWeight: 25, CurrentWeight: floatPtr(35.7), StudentAverage: floatPtr(91.0)},
					{Category: CategoryT, CourseWeight: 15, CurrentWeight: floatPtr(21.4), StudentAverage: floatPtr(84.5)},
					{Category: CategoryC, CourseWeight: 10, CurrentWeight: floatPtr(14.3), StudentAverage: floatPtr(89.0)},
					{Category: CategoryA, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(87.8)},
					{Category: CategoryO, CourseWeight: 30, CurrentWeight: floatPtr(0)},
				},
				Assignments: []Assignment{
					{
						ID:         "mhf_1",
						Title:      "Unit 1: Polynomial Functions Test",
						OrderIndex: 0,
						Feedback:   "Strong algebraic reasoning; watch sign changes in factored form.",
						Scores: []CategoryScore{
							{Category: CategoryK, Earned: 18, Possible: 20, Weight: 10},
							{Category: CategoryT, Earned: 8.5, Possible: 10, Weight: 10},
							{Category: CategoryC, Earned: 9, Possible: 10, Weight: 5},
							{Category: CategoryA, Earned: 13, Possible: 15, Weight: 10},
						},
					},
					{
						ID:         "mhf_2",
						Title:      "Unit 2: Rational Functions Quiz (Formative)",
						OrderIndex: 1,
						Feedback:   "Practice asymptotic behaviour before unit test.",
						Scores: []CategoryScore{
							{Category: CategoryK, Earned: 9, Possible: 10, Weight: 0},
						},
					},
					{
						ID:         "mhf_3",
						Title:      "Unit 3: Trigonometric Equations Test",
						OrderIndex: 2,
						Scores: []CategoryScore{
							{Category: CategoryK, Earned: 23, Possible: 25, Weight: 10},
							{Category: CategoryT, Earned: 8.4, Possible: 10, Weight: 10},
							{Category: CategoryC, Earned: 8.8, Possible: 10, Weight: 5},
							{Category: CategoryA, Earned: 17.8, Possible: 20, Weight: 10},
						},
					},
				},
			},
			{
				ID:            currentSemID + "::ICS4U1-01::2",
				SemesterID:    currentSemID,
				Code:          "ICS4U1-01",
				Name:          "Computer Science",
				SubjectID:     "90102",
				Block:         "2",
				Room:          "108",
				StartDate:     timePtr(currentStart),
				EndDate:       timePtr(currentEnd),
				CurrentMark:   floatPtr(94.3),
				MidtermMark:   floatPtr(93.0),
				Status:        StatusOpen,
				LastSyncedAt:  timePtr(syncedAt),
				LastMarkDelta: floatPtr(0.6),
				CategoryWeights: []CategoryWeight{
					{Category: CategoryK, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(96.0)},
					{Category: CategoryT, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(92.5)},
					{Category: CategoryC, CourseWeight: 10, CurrentWeight: floatPtr(14.3), StudentAverage: floatPtr(95.0)},
					{Category: CategoryA, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(94.0)},
					{Category: CategoryO, CourseWeight: 30, CurrentWeight: floatPtr(0)},
				},
				Assignments: []Assignment{
					{
						ID:         "ics_1",
						Title:      "Recursion & Backtracking Lab",
						OrderIndex: 0,
						Feedback:   "Clean base cases and thorough edge-case unit tests.",
						Scores: []CategoryScore{
							{Category: CategoryK, Earned: 19.2, Possible: 20, Weight: 8},
							{Category: CategoryT, Earned: 18.5, Possible: 20, Weight: 10},
							{Category: CategoryA, Earned: 23.5, Possible: 25, Weight: 10},
						},
					},
					{
						ID:         "ics_2",
						Title:      "OOP Architecture Project",
						OrderIndex: 1,
						Scores: []CategoryScore{
							{Category: CategoryC, Earned: 19, Possible: 20, Weight: 8},
							{Category: CategoryA, Earned: 28.2, Possible: 30, Weight: 12},
						},
					},
				},
			},
			{
				ID:           currentSemID + "::SPH4U1-03::3",
				SemesterID:   currentSemID,
				Code:         "SPH4U1-03",
				Name:         "Physics",
				Block:        "3",
				Room:         "305",
				StartDate:    timePtr(currentStart),
				EndDate:      timePtr(currentEnd),
				CurrentMark:  floatPtr(83.6),
				MidtermMark:  floatPtr(82.0),
				Status:       StatusClosedCached,
				StatusNote:   "Please see teacher for current status regarding achievement in the course",
				LastSyncedAt: timePtr(closedSyncedAt),
				CategoryWeights: []CategoryWeight{
					{Category: CategoryK, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(85.0)},
					{Category: CategoryT, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(80.5)},
					{Category: CategoryC, CourseWeight: 10, CurrentWeight: floatPtr(14.3), StudentAverage: floatPtr(88.0)},
					{Category: CategoryA, CourseWeight: 20, CurrentWeight: floatPtr(28.6), StudentAverage: floatPtr(83.1)},
					{Category: CategoryO, CourseWeight: 30, CurrentWeight: floatPtr(0)},
				},
				Assignments: []Assignment{
					{
						ID:         "sph_1",
						Title:      "Dynamics & Free-Body Diagrams Lab",
						OrderIndex: 0,
						Feedback:   "Good error propagation analysis.",
						Scores: []CategoryScore{
							{Category: CategoryT, Earned: 16.1, Possible: 20, Weight: 10},
							{Category: CategoryC, Earned: 8.8, Possible: 10, Weight: 5},
						},
					},
					{
						ID:         "sph_2",
						Title:      "Energy & Momentum Unit Test",
						OrderIndex: 1,
						Scores: []CategoryScore{
							{Category: CategoryK, Earned: 17, Possible: 20, Weight: 10},
							{Category: CategoryA, Earned: 16.6, Possible: 20, Weight: 10},
						},
					},
				},
			},
			{
				ID:           currentSemID + "::ENG4U1-04::4",
				SemesterID:   currentSemID,
				Code:         "ENG4U1-04",
				Name:         "English",
				SubjectID:    "90104",
				Block:        "4",
				Room:         "221",
				StartDate:    timePtr(currentStart),
				EndDate:      timePtr(currentEnd),
				CurrentMark:  floatPtr(85.2),
				MidtermMark:  floatPtr(84.0),
				Status:       StatusOpen,
				LastSyncedAt: timePtr(syncedAt),
				CategoryWeights: []CategoryWeight{
					{Category: CategoryK, CourseWeight: 17.5, CurrentWeight: floatPtr(25.0), StudentAverage: floatPtr(86.0)},
					{Category: CategoryT, CourseWeight: 17.5, CurrentWeight: floatPtr(25.0), StudentAverage: floatPtr(84.0)},
					{Category: CategoryC, CourseWeight: 17.5, CurrentWeight: floatPtr(25.0), StudentAverage: floatPtr(86.5)},
					{Category: CategoryA, CourseWeight: 17.5, CurrentWeight: floatPtr(25.0), StudentAverage: floatPtr(84.3)},
					{Category: CategoryO, CourseWeight: 30, CurrentWeight: floatPtr(0)},
				},
				Assignments: []Assignment{
					{
						ID:         "eng_1",
						Title:      "Hamlet Literary Criticism Essay",
						OrderIndex: 0,
						Feedback:   "Compelling thesis; tighten transitions in body paragraph 3.",
						Scores: []CategoryScore{
							{Category: CategoryK, Earned: 17.2, Possible: 20, Weight: 10},
							{Category: CategoryT, Earned: 16.8, Possible: 20, Weight: 10},
							{Category: CategoryC, Earned: 17.3, Possible: 20, Weight: 10},
							{Category: CategoryA, Earned: 16.86, Possible: 20, Weight: 10},
						},
					},
				},
			},
		},
	}

	prevSem2Start := time.Date(2026, time.February, 2, 0, 0, 0, 0, time.UTC)
	prevSem2End := time.Date(2026, time.June, 25, 0, 0, 0, 0, time.UTC)
	prevSem2Sync := time.Date(2026, time.June, 24, 16, 0, 0, 0, time.UTC)

	prevSem2 := Semester{
		ID:         prevSem2ID,
		Label:      "2025–2026 Semester 2",
		StartDate:  timePtr(prevSem2Start),
		EndDate:    timePtr(prevSem2End),
		IsArchived: true,
		Courses: []Course{
			{
				ID:           prevSem2ID + "::MCR3U1-01::1",
				SemesterID:   prevSem2ID,
				Code:         "MCR3U1-01",
				Name:         "Functions",
				Block:        "1",
				Room:         "210",
				StartDate:    timePtr(prevSem2Start),
				EndDate:      timePtr(prevSem2End),
				CurrentMark:  floatPtr(90.5),
				MidtermMark:  floatPtr(88.0),
				FinalMark:    floatPtr(91.0),
				Status:       StatusClosedCached,
				LastSyncedAt: timePtr(prevSem2Sync),
				CategoryWeights: []CategoryWeight{
					{Category: CategoryK, CourseWeight: 25, StudentAverage: floatPtr(92.0)},
					{Category: CategoryT, CourseWeight: 15, StudentAverage: floatPtr(88.0)},
					{Category: CategoryC, CourseWeight: 10, StudentAverage: floatPtr(90.0)},
					{Category: CategoryA, CourseWeight: 20, StudentAverage: floatPtr(91.0)},
					{Category: CategoryO, CourseWeight: 30, StudentAverage: floatPtr(91.5)},
				},
				Assignments: []Assignment{
					{
						ID:         "mcr_final",
						Title:      "Final Exam",
						OrderIndex: 0,
						Scores: []CategoryScore{
							{Category: CategoryO, Earned: 91.5, Possible: 100, Weight: 30},
						},
					},
				},
			},
			{
				ID:           prevSem2ID + "::SCH3U1-02::2",
				SemesterID:   prevSem2ID,
				Code:         "SCH3U1-02",
				Name:         "Chemistry",
				Block:        "2",
				Room:         "309",
				StartDate:    timePtr(prevSem2Start),
				EndDate:      timePtr(prevSem2End),
				CurrentMark:  floatPtr(87.2),
				MidtermMark:  floatPtr(85.0),
				FinalMark:    floatPtr(88.0),
				Status:       StatusClosedCached,
				LastSyncedAt: timePtr(prevSem2Sync),
			},
			{
				ID:           prevSem2ID + "::ICS3U1-01::3",
				SemesterID:   prevSem2ID,
				Code:         "ICS3U1-01",
				Name:         "Introduction to Computer Science",
				Block:        "3",
				Room:         "108",
				StartDate:    timePtr(prevSem2Start),
				EndDate:      timePtr(prevSem2End),
				CurrentMark:  floatPtr(95.8),
				FinalMark:    floatPtr(96.0),
				Status:       StatusClosedCached,
				LastSyncedAt: timePtr(prevSem2Sync),
			},
		},
	}

	prevSem1Start := time.Date(2025, time.September, 2, 0, 0, 0, 0, time.UTC)
	prevSem1End := time.Date(2026, time.January, 29, 0, 0, 0, 0, time.UTC)
	prevSem1Sync := time.Date(2026, time.January, 28, 16, 0, 0, 0, time.UTC)

	prevSem1 := Semester{
		ID:         prevSem1ID,
		Label:      "2025–2026 Semester 1",
		StartDate:  timePtr(prevSem1Start),
		EndDate:    timePtr(prevSem1End),
		IsArchived: true,
		Courses: []Course{
			{
				ID:           prevSem1ID + "::ENG3U1-03::1",
				SemesterID:   prevSem1ID,
				Code:         "ENG3U1-03",
				Name:         "English (Grade 11)",
				Block:        "1",
				Room:         "219",
				StartDate:    timePtr(prevSem1Start),
				EndDate:      timePtr(prevSem1End),
				CurrentMark:  floatPtr(84.5),
				FinalMark:    floatPtr(85.0),
				Status:       StatusClosedCached,
				LastSyncedAt: timePtr(prevSem1Sync),
			},
			{
				ID:           prevSem1ID + "::SPH3U1-01::2",
				SemesterID:   prevSem1ID,
				Code:         "SPH3U1-01",
				Name:         "Physics (Grade 11)",
				Block:        "2",
				Room:         "305",
				StartDate:    timePtr(prevSem1Start),
				EndDate:      timePtr(prevSem1End),
				CurrentMark:  floatPtr(86.0),
				FinalMark:    floatPtr(86.0),
				Status:       StatusClosedCached,
				LastSyncedAt: timePtr(prevSem1Sync),
			},
		},
	}

	return []Semester{currentSemester, prevSem2, prevSem1}
}
