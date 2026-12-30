// SPDX-License-Identifier: MIT

package backup

import (
	"errors"
	"reflect"
	"testing"
)

func sampleEnvelope() Envelope {
	return Envelope{
		Datasets: []string{
			`{"schemaVersion":1,"accounts":[{"id":"a1"}]}`,
			`{"schemaVersion":1,"accounts":[{"id":"b1"},{"id":"b2"}]}`,
		},
		WorkspaceRegistry: `{"activeId":"w1","workspaces":[{"id":"w1","name":"Personal"},{"id":"w2","name":"Side business"}]}`,
		Appearance:        Appearance{Theme: `{"accent":"#2e8b57"}`, Fonts: "data:font/woff2;base64,AA==", Banner: "data:image/png;base64,BB==", Prefs: `{"compact":true}`},
	}
}

func TestEnvelopeRoundTrip(t *testing.T) {
	in := sampleEnvelope()
	blob, err := MarshalEnvelope(in)
	if err != nil {
		t.Fatalf("MarshalEnvelope: %v", err)
	}
	out, err := UnmarshalEnvelope(blob)
	if err != nil {
		t.Fatalf("UnmarshalEnvelope: %v", err)
	}
	// Marshal stamps the current schema version; compare with that set.
	in.SchemaVersion = EnvelopeSchemaVersion
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round-trip changed the envelope:\n in = %+v\nout = %+v", in, out)
	}
	if len(out.Datasets) != 2 || out.WorkspaceRegistry == "" || out.Appearance.Fonts == "" {
		t.Errorf("round-trip dropped data: %+v", out)
	}
}

func TestUnmarshalEnvelopeVersioning(t *testing.T) {
	// Unversioned (v0) is accepted as v1.
	v0, err := UnmarshalEnvelope([]byte(`{"datasets":["{}"]}`))
	if err != nil || v0.SchemaVersion != 1 {
		t.Errorf("unversioned envelope: ver=%d err=%v", v0.SchemaVersion, err)
	}
	// A newer-than-supported version is rejected as ErrNewer, even if a future
	// version changes the shape of other fields.
	for _, raw := range []string{
		`{"schemaVersion":999,"datasets":[]}`,
		`{"schemaVersion":999,"datasets":{"not":"a list"}}`,
	} {
		if !NewerEnvelope([]byte(raw)) {
			t.Errorf("NewerEnvelope(%s) = false, want true", raw)
		}
		if _, err := UnmarshalEnvelope([]byte(raw)); !errors.Is(err, ErrNewer) {
			t.Errorf("UnmarshalEnvelope(%s) err = %v, want ErrNewer", raw, err)
		}
	}
	for _, raw := range []string{
		`{"schemaVersion":1,"datasets":["{}"]}`,
		`{"datasets":["{}"]}`,
		`{"schemaVersion":"999"}`,
		`not json`,
	} {
		if NewerEnvelope([]byte(raw)) {
			t.Errorf("NewerEnvelope(%s) = true, want false", raw)
		}
	}
}

func TestUnmarshalEnvelopeRejectsMisalignedWorkspaces(t *testing.T) {
	for _, tc := range []struct {
		name     string
		registry string
		datasets []string
	}{
		{"missing dataset", `{"activeId":"w1","workspaces":[{"id":"w1"},{"id":"w2"}]}`, []string{`{}`}},
		{"extra dataset", `{"activeId":"w1","workspaces":[{"id":"w1"}]}`, []string{`{}`, `{}`}},
		{"missing active", `{"workspaces":[{"id":"w1"}]}`, []string{`{}`}},
		{"duplicate ID", `{"activeId":"w1","workspaces":[{"id":"w1"},{"id":"w1"}]}`, []string{`{}`, `{}`}},
		{"empty ID", `{"activeId":"w1","workspaces":[{"id":"w1"},{"id":""}]}`, []string{`{}`, `{}`}},
		{"malformed registry", `{"activeId":`, []string{`{}`}},
		{"invalid dataset", `{"activeId":"w1","workspaces":[{"id":"w1"}]}`, []string{`null`}},
		{"no registry for two", "", []string{`{}`, `{}`}},
		{"no datasets", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			blob, err := MarshalEnvelope(Envelope{WorkspaceRegistry: tc.registry, Datasets: tc.datasets})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := UnmarshalEnvelope(blob); err == nil {
				t.Fatal("invalid backup should be rejected before restore")
			}
		})
	}
}

func TestIsEnvelope(t *testing.T) {
	env, _ := MarshalEnvelope(sampleEnvelope())
	if !IsEnvelope(env) {
		t.Error("a full-backup envelope should be detected as one")
	}
	// A single-workspace dataset (no datasets array) is NOT an envelope.
	dataset := []byte(`{"schemaVersion":1,"accounts":[],"transactions":[]}`)
	if IsEnvelope(dataset) {
		t.Error("a single dataset must not be mistaken for a full-backup envelope")
	}
	if IsEnvelope([]byte("not json")) {
		t.Error("garbage is not an envelope")
	}
}

// The datasets are in the order of the workspaces in the file, whatever the order is on this device.
func TestHouseholdIsFoundByItsWorkspace(t *testing.T) {
	const home, business = `{"home":1}`, `{"business":1}`
	registry := `{"activeId":"home","workspaces":[{"id":"business"},{"id":"home"}]}`
	for name, tt := range map[string]struct {
		envelope Envelope
		id, want string
	}{
		"the open one":              {Envelope{WorkspaceRegistry: registry, Datasets: []string{business, home}}, "business", business},
		"the second one":            {Envelope{WorkspaceRegistry: registry, Datasets: []string{business, home}}, "home", home},
		"not in the backup":         {Envelope{WorkspaceRegistry: registry, Datasets: []string{business, home}}, "holiday", home},
		"a backup without any list": {Envelope{Datasets: []string{home}}, "business", home},
	} {
		if got := tt.envelope.Household(tt.id); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

func TestImportRejectsNegativeSchemaVersion(t *testing.T) {
	raw := []byte(`{"schemaVersion":-1,"datasets":["{}"]}`)
	if _, err := UnmarshalEnvelope(raw); err == nil {
		t.Fatal("negative envelope schemaVersion was accepted")
	}
}
