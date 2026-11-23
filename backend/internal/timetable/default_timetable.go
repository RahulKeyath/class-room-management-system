package timetable

// defaultPeriod is a period of the bell schedule seeded into institutions without one.
type defaultPeriod struct {
	Name      string
	StartTime string // "HH:MM"
	EndTime   string // "HH:MM"
	IsBreak   bool
}

// defaultPeriods is the standard school day. Breaks are numbered with the
// teaching periods, so a period's number is its position in the day.
var defaultPeriods = []defaultPeriod{
	{Name: "Period 1", StartTime: "08:00", EndTime: "08:45"},
	{Name: "Period 2", StartTime: "08:45", EndTime: "09:30"},
	{Name: "Morning Break", StartTime: "09:30", EndTime: "09:45", IsBreak: true},
	{Name: "Period 3", StartTime: "09:45", EndTime: "10:30"},
	{Name: "Period 4", StartTime: "10:30", EndTime: "11:15"},
	{Name: "Lunch Break", StartTime: "11:15", EndTime: "12:00", IsBreak: true},
	{Name: "Period 5", StartTime: "12:00", EndTime: "12:45"},
	{Name: "Period 6", StartTime: "12:45", EndTime: "13:30"},
}

// demoSlot is one class of a demo section's week; Period is the period number.
type demoSlot struct {
	Day    int16
	Period int32
	Course string
	Room   string
}

// demoTimetable is the week seeded for a demo section in the current term.
type demoTimetable struct {
	LocalPart   string // the teacher's email local part
	GradeCode   string
	SectionName string
	Slots       []demoSlot
}

// demoTimetables give the demo teacher a week in Grade 1, Section A and in
// Grade 10, Section A (the demo student's section). The two never share a
// period, so the teacher is never double-booked.
var demoTimetables = []demoTimetable{
	{
		LocalPart: "j.carter", GradeCode: "G1", SectionName: "A",
		Slots: []demoSlot{
			{1, 1, "MATH", "101"}, {1, 2, "ENG", "101"}, {1, 7, "CS", "Lab 1"},
			{2, 1, "ENG", "101"}, {2, 2, "MATH", "101"}, {2, 8, "CHEM", "Lab 2"},
			{3, 1, "MATH", "101"}, {3, 2, "PHY", "101"}, {3, 7, "ENG", "101"},
			{4, 1, "CHEM", "Lab 2"}, {4, 2, "MATH", "101"}, {4, 8, "CS", "Lab 1"},
			{5, 1, "MATH", "101"}, {5, 2, "ENG", "101"},
		},
	},
	{
		LocalPart: "j.carter", GradeCode: "G10", SectionName: "A",
		Slots: []demoSlot{
			{1, 4, "MATH", "402"}, {1, 5, "PHY", "Lab 3"},
			{2, 4, "PHY", "Lab 3"}, {2, 5, "MATH", "402"}, {2, 7, "MATH", "402"},
			{3, 4, "MATH", "402"}, {3, 5, "PHY", "Lab 3"}, {3, 8, "PHY", "Lab 3"},
			{4, 4, "PHY", "Lab 3"}, {4, 5, "MATH", "402"},
			{5, 4, "MATH", "402"}, {5, 5, "PHY", "Lab 3"}, {5, 7, "PHY", "Lab 3"},
		},
	},
}
