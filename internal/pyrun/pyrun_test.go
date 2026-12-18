package pyrun

import (
	"testing"
	"time"
)

func TestHuman(t *testing.T) {
	for d, want := range map[time.Duration]string{
		15 * time.Second:            "15 s",
		2 * time.Minute:             "2 daq",
		6 * time.Hour:               "6 soat",
		90 * time.Minute:            "1 soat 30 daq",
		0:                           "0 s",
		time.Minute + 5*time.Second: "1 daq 5 s",
	} {
		if got := Human(d); got != want {
			t.Errorf("%s: %q, kutilgan %q", d, got, want)
		}
	}
}
