/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package redact_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/redact"
)

func TestURLUserinfo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, in, want string
	}{
		{
			name: "user and password",
			in:   `Get "tcp://user:hunter2@host:2376/v1.47/_ping": dial tcp: refused`,
			want: `Get "tcp://***@host:2376/v1.47/_ping": dial tcp: refused`,
		},
		{
			name: "user only",
			in:   "https://token@registry.example",
			want: "https://***@registry.example",
		},
		{
			name: "unescaped at in password",
			in:   "tcp://u:p@ss@host:2376",
			want: "tcp://***@host:2376",
		},
		{
			name: "unescaped slash in password",
			in:   "tcp://u:pa/ss@host:2376",
			want: "tcp://***@host:2376",
		},
		{
			name: "no userinfo",
			in:   "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
			want: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
		},
		{
			name: "at sign after the URL is kept",
			in:   "tcp://host:2376 refused for admin@example.com",
			want: "tcp://host:2376 refused for admin@example.com",
		},
		{name: "several URLs", in: "a://x:y@h1 b://z@h2", want: "a://***@h1 b://***@h2"},
		{name: "empty", in: "", want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := redact.URLUserinfo(tc.in); got != tc.want {
				t.Errorf("URLUserinfo(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestQueryTicket(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, in, want string
	}{
		{
			"only parameter",
			"/api/stream/events?ticket=abc-DEF_123",
			"/api/stream/events?ticket=***",
		},
		{
			"followed by other parameters",
			"/api/stream/terminal?ticket=abc&containerId=c1",
			"/api/stream/terminal?ticket=***&containerId=c1",
		},
		{
			"after other parameters",
			"/api/stream/terminal?containerId=c1&ticket=abc",
			"/api/stream/terminal?containerId=c1&ticket=***",
		},
		{
			"inside quotes",
			`GET "wss://h/api/stream/events?ticket=abc": 401`,
			`GET "wss://h/api/stream/events?ticket=***": 401`,
		},
		{
			"slog-escaped quote",
			`{"err":"Get \"wss://h/api/stream/events?ticket=abc\": 401"}`,
			`{"err":"Get \"wss://h/api/stream/events?ticket=***\": 401"}`,
		},
		{"before a fragment", "/x?ticket=abc#frag", "/x?ticket=***#frag"},
		{"several", "/a?ticket=1 /b?ticket=2", "/a?ticket=*** /b?ticket=***"},
		{"not a query parameter", "the ticket=abc was rejected", "the ticket=abc was rejected"},
		{"similar parameter name", "/x?subticket=abc", "/x?subticket=abc"},
		{"empty", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := redact.QueryTicket(tc.in); got != tc.want {
				t.Errorf("QueryTicket(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestCredentials_AppliesEveryScrubber(t *testing.T) {
	t.Parallel()

	in := "dial wss://u:p@host/api/stream/events?ticket=abc failed"
	want := "dial wss://***@host/api/stream/events?ticket=*** failed"

	if got := redact.Credentials(in); got != want {
		t.Errorf("Credentials(%q) = %q, want %q", in, got, want)
	}
}

// inspectFixture is a container inspect and a service inspect folded into one document: every place
// the daemon puts environment values and log-driver options, Spec and PreviousSpec both.
const inspectFixture = `{
  "Id": "ctr-1",
  "Config": {"Env": ["DB_PASSWORD=hunter2", "INHERITED", "EMPTY="]},
  "HostConfig": {"LogConfig": {"Type": "splunk", "Config": {
    "splunk-token": "plain-token-value",
    "splunk-url": "https://user:secret@splunk.local:8088",
    "max-size": "10m",
    "acme-option": "who-knows"
  }}},
  "Spec": {"TaskTemplate": {
    "ContainerSpec": {"Env": ["API_KEY=spec-secret"]},
    "LogDriver": {"Name": "loki", "Options": {"loki-url": "https://u:p@loki/api", "max-file": "3"}}
  }},
  "PreviousSpec": {"TaskTemplate": {
    "ContainerSpec": {"Env": ["API_KEY=previous-secret"]},
    "LogDriver": {"Name": "fluentd", "Options": {"fluentd-address": "tcp://fluent:24224"}}
  }},
  "Version": {"Index": 12345678901234567}
}`

func redactedFixture(t *testing.T) (document string, tree map[string]any) {
	t.Helper()

	redacted, err := redact.InspectEnv([]byte(inspectFixture))
	if err != nil {
		t.Fatalf("InspectEnv: %v", err)
	}

	err = json.Unmarshal(redacted, &tree)
	if err != nil {
		t.Fatalf("the redacted document does not parse: %v", err)
	}

	return string(redacted), tree
}

func path(t *testing.T, tree any, keys ...string) any {
	t.Helper()

	for _, key := range keys {
		object, ok := tree.(map[string]any)
		if !ok {
			t.Fatalf("%v is not an object on the way to %q", tree, key)
		}

		tree = object[key]
	}

	return tree
}

// TestInspectEnv_NoSecretSurvives: no value the fixture carries as a secret is anywhere in the
// redacted document, whichever field it was in.
func TestInspectEnv_NoSecretSurvives(t *testing.T) {
	t.Parallel()

	out, _ := redactedFixture(t)

	for _, secret := range []string{
		"hunter2", "plain-token-value", "user:secret", "spec-secret", "previous-secret",
		"u:p@loki", "who-knows", "fluent:24224",
	} {
		if strings.Contains(out, secret) {
			t.Errorf("redacted document still carries %q: %s", secret, out)
		}
	}
}

// TestInspectEnv_EnvKeepsTheNames: every Env array loses its values and keeps its names, in Config,
// Spec and PreviousSpec. An entry with no "=" sets nothing and stays as it was.
func TestInspectEnv_EnvKeepsTheNames(t *testing.T) {
	t.Parallel()

	_, tree := redactedFixture(t)

	cases := []struct {
		name string
		keys []string
		want []any
	}{
		{"Config", []string{"Config", "Env"}, []any{
			"DB_PASSWORD=" + redact.Marker, "INHERITED", "EMPTY=" + redact.Marker,
		}},
		{
			"Spec",
			[]string{"Spec", "TaskTemplate", "ContainerSpec", "Env"},
			[]any{"API_KEY=" + redact.Marker},
		},
		{"PreviousSpec", []string{"PreviousSpec", "TaskTemplate", "ContainerSpec", "Env"}, []any{
			"API_KEY=" + redact.Marker,
		}},
	}

	for _, tc := range cases {
		got, _ := path(t, tree, tc.keys...).([]any)
		if len(got) != len(tc.want) {
			t.Errorf("%s Env = %v, want %v", tc.name, got, tc.want)

			continue
		}

		for idx := range got {
			if got[idx] != tc.want[idx] {
				t.Errorf("%s Env = %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}

// TestInspectEnv_LogOptions: an option keeps its key, and its value only when the key is on the
// allowlist of known settings. A plain token, an option of a driver nobody listed, and a URL
// carrying credentials are all redacted — the last is what redact.Credentials alone would catch,
// and the first two are what it would let through.
func TestInspectEnv_LogOptions(t *testing.T) {
	t.Parallel()

	_, tree := redactedFixture(t)

	cases := []struct {
		name string
		keys []string
		want string
	}{
		{
			"a plain splunk-token",
			[]string{"HostConfig", "LogConfig", "Config", "splunk-token"},
			redact.Marker,
		},
		{
			"an unknown driver option",
			[]string{"HostConfig", "LogConfig", "Config", "acme-option"},
			redact.Marker,
		},
		{
			"a credential-bearing URL",
			[]string{"HostConfig", "LogConfig", "Config", "splunk-url"},
			redact.Marker,
		},
		{
			"an allowlisted max-size",
			[]string{"HostConfig", "LogConfig", "Config", "max-size"},
			"10m",
		},
		{
			"a Spec log driver URL",
			[]string{"Spec", "TaskTemplate", "LogDriver", "Options", "loki-url"},
			redact.Marker,
		},
		{
			"an allowlisted Spec max-file",
			[]string{"Spec", "TaskTemplate", "LogDriver", "Options", "max-file"},
			"3",
		},
		{
			"a PreviousSpec log driver address",
			[]string{"PreviousSpec", "TaskTemplate", "LogDriver", "Options", "fluentd-address"},
			redact.Marker,
		},
		{"the driver name", []string{"HostConfig", "LogConfig", "Type"}, "splunk"},
	}

	for _, tc := range cases {
		if got := path(t, tree, tc.keys...); got != tc.want {
			t.Errorf("%s = %v, want %q", tc.name, got, tc.want)
		}
	}
}

// TestInspectEnv_KeepsTheRest: what is not a secret comes back exactly, a large number included —
// decoding it as a float would round it.
func TestInspectEnv_KeepsTheRest(t *testing.T) {
	t.Parallel()

	out, tree := redactedFixture(t)

	if !strings.Contains(out, `"Index":12345678901234567`) {
		t.Errorf("the version index lost its spelling: %s", out)
	}

	if path(t, tree, "Id") != "ctr-1" {
		t.Errorf("Id = %v, want ctr-1", path(t, tree, "Id"))
	}
}

// TestInspectEnv_RefusesWhatDoesNotParse: a document it cannot read is an error, so nothing unread
// is passed on as if it had been redacted.
func TestInspectEnv_RefusesWhatDoesNotParse(t *testing.T) {
	t.Parallel()

	_, err := redact.InspectEnv([]byte(`{"Config": {"Env": ["A=1"]`))
	if err == nil {
		t.Error("a truncated document was accepted")
	}
}

func TestConfigData(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, in, want string
	}{
		{
			name: "the payload is replaced and the metadata kept",
			in:   `{"ID":"cfg-1","Version":{"Index":12},"Spec":{"Name":"app.conf","Labels":{"a":"b"},"Data":"cGFzcz1odW50ZXIy"}}`,
			want: `{"ID":"cfg-1","Spec":{"Data":"[redacted]","Labels":{"a":"b"},"Name":"app.conf"},"Version":{"Index":12}}`,
		},
		{
			name: "an empty payload is still marked, so no reader takes it for the content",
			in:   `{"Spec":{"Name":"empty","Data":""}}`,
			want: `{"Spec":{"Data":"[redacted]","Name":"empty"}}`,
		},
		{
			name: "a document with no payload is left as it is",
			in:   `{"Spec":{"Name":"app.conf"}}`,
			want: `{"Spec":{"Name":"app.conf"}}`,
		},
		{
			name: "only the config's own Spec is touched",
			in:   `{"Spec":{"Name":"app.conf"},"Other":{"Data":"kept"}}`,
			want: `{"Other":{"Data":"kept"},"Spec":{"Name":"app.conf"}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := redact.ConfigData([]byte(tc.in))
			if err != nil {
				t.Fatalf("ConfigData: %v", err)
			}

			if string(got) != tc.want {
				t.Errorf("ConfigData(%s)\n got %s\nwant %s", tc.in, got, tc.want)
			}
		})
	}
}

func TestConfigData_RefusesWhatDoesNotParse(t *testing.T) {
	t.Parallel()

	_, err := redact.ConfigData([]byte(`{"Spec":{"Data":"cGFzcw==`))
	if err == nil {
		t.Fatal("ConfigData accepted a truncated document; want an error, never the input back")
	}
}
