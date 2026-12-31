package config

import (
	"testing"
	"time"
)

// A full Settings snapshot saved by the UI must not roll back fields the
// backend owns. Before this, connecting to a profile and then saving any
// setting from a page opened earlier reverted LastProfileID (and the failover
// cooldowns), so auto-connect went back to the previous server.
func TestSaveUserSettingsPreservesRuntimeOwnedFields(t *testing.T) {
	s := isolatedStore(t)
	now := time.Now().Truncate(time.Second)

	if err := s.UpdateSettings(func(st *Settings) {
		st.LastProfileID = "profile-new"
		st.LastEmergencyFailover = now
		st.LastWarpFailoverAt = now
		st.ScheduleRules = []ScheduleRule{{
			ID: "r1", Action: ScheduleActionConnect, Time: "08:00",
			Enabled: true, LastRun: "2026-01-01T08:00",
		}}
		st.AutoConnect = true
	}); err != nil {
		t.Fatal(err)
	}

	incoming := Settings{
		LastProfileID:         "profile-old",
		LastEmergencyFailover: time.Time{},
		LastWarpFailoverAt:    time.Time{},
		AutoConnect:           true,
		Theme:                 "dark",
		ScheduleRules: []ScheduleRule{{
			ID: "r1", Action: ScheduleActionConnect, Time: "09:00", Enabled: true,
		}},
	}
	if err := s.SaveUserSettings(incoming); err != nil {
		t.Fatal(err)
	}

	got := s.GetSettings()
	if got.LastProfileID != "profile-new" {
		t.Fatalf("LastProfileID = %q, want backend-owned profile-new", got.LastProfileID)
	}
	if !got.LastEmergencyFailover.Equal(now) {
		t.Fatalf("LastEmergencyFailover was rolled back to %v", got.LastEmergencyFailover)
	}
	if !got.LastWarpFailoverAt.Equal(now) {
		t.Fatalf("LastWarpFailoverAt was rolled back to %v", got.LastWarpFailoverAt)
	}
	if len(got.ScheduleRules) != 1 {
		t.Fatalf("ScheduleRules length = %d, want 1", len(got.ScheduleRules))
	}
	if got.ScheduleRules[0].LastRun != "2026-01-01T08:00" {
		t.Fatalf("schedule LastRun was dropped: %q", got.ScheduleRules[0].LastRun)
	}
	if got.ScheduleRules[0].Time != "09:00" {
		t.Fatalf("user-edited schedule time was overwritten: %q", got.ScheduleRules[0].Time)
	}
	if got.Theme != "dark" {
		t.Fatalf("Theme = %q, want the user's value", got.Theme)
	}
}
