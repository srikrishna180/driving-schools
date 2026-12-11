package domain

import (
	"reflect"
	"testing"
)

// Empty has to mean "not restricted", not "teaches nothing". Every
// instructor row predating this feature is empty, as is every row in a
// clone that does not teach driving — reading empty as a restriction
// would empty the calendar for all of them.
func TestAnInstructorWithNoListTeachesAnything(t *testing.T) {
	for _, want := range []string{"manual", "automatic", ""} {
		if !TeachesTransmission("", want) {
			t.Errorf("an unrestricted instructor refused %q", want)
		}
	}
}

func TestAskingForNothingMatchesEverybody(t *testing.T) {
	for _, stored := range []string{"", "manual", "automatic", "manual,automatic"} {
		if !TeachesTransmission(stored, "") {
			t.Errorf("instructor %q refused a request that named no transmission", stored)
		}
	}
}

func TestWhoCanTakeAManualLesson(t *testing.T) {
	cases := []struct {
		stored string
		want   bool
	}{
		{"manual", true},
		{"manual,automatic", true},
		{"automatic,manual", true},
		{"automatic", false},
		{" Manual , Automatic ", true}, // saved by hand, spacing and case
		{"MANUAL", true},
	}
	for _, c := range cases {
		if got := TeachesTransmission(c.stored, "manual"); got != c.want {
			t.Errorf("TeachesTransmission(%q, manual) = %v, want %v", c.stored, got, c.want)
		}
	}
}

func TestStoringAList(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want string
	}{
		{"both", []string{"automatic", "manual"}, "automatic,manual"},
		{"one", []string{"manual"}, "manual"},
		{"none", nil, ""},
		{"blanks are dropped", []string{"", "manual", "  "}, "manual"},
		{"normalised", []string{" Manual ", "AUTOMATIC"}, "manual,automatic"},
		{"deduplicated", []string{"manual", "Manual", "manual"}, "manual"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := JoinTransmissions(c.in); got != c.want {
				t.Errorf("JoinTransmissions(%v) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestReadingAListBack(t *testing.T) {
	if got := ParseTransmissions("manual,automatic"); !reflect.DeepEqual(got, []string{"manual", "automatic"}) {
		t.Errorf("got %v", got)
	}
	if got := ParseTransmissions(""); got != nil {
		t.Errorf("empty gave %v, want nil", got)
	}
	if got := ParseTransmissions(" , , "); got != nil {
		t.Errorf("separators alone gave %v, want nil", got)
	}
}
