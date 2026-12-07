package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/WallfacerTech/openapi-cli-generator/cli"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestServiceLinesPointAtLocalhostInsideTheVM(t *testing.T) {
	manifest := map[string]interface{}{
		"services": []interface{}{
			map[string]interface{}{"name": "web", "ports": []interface{}{
				map[string]interface{}{"name": "http", "port": float64(3000)},
				map[string]interface{}{"name": "ws", "port": float64(3001)},
			}},
			map[string]interface{}{"name": "worker"},
		},
	}

	got := serviceLines(manifest)
	want := []string{
		"  web             port 3000, http://localhost:3000",
		"  web             port 3001, http://localhost:3001",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("serviceLines = %q, want %q", got, want)
	}
	if lines := serviceLines(nil); len(lines) != 0 {
		t.Errorf("a missing manifest should list no services, got %q", lines)
	}
}

// A Sophon without public service URLs returns no port_mappings on the VM, so
// up must finish on ready alone and print no public URL.
func TestUpCompletesWithoutPortMappings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1/accounts/acct/environments/env"):
			_, _ = w.Write([]byte(`{"data":{"id":"env","base_snapshot":{"id":"snap","status":"ready"},"manifest":{"services":[{"name":"web","run":"pnpm dev","ports":[{"name":"http","port":8081}]}]}}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/accounts/acct/vms"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"data":{"id":"vm1","status":"creating","ready":false}}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1/accounts/acct/vms/vm1"):
			_, _ = w.Write([]byte(`{"data":{"id":"vm1","status":"running","ready":true}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	viper.Set("server", server.URL)
	t.Cleanup(func() { viper.Set("server", "") })

	previous := cli.Root
	cli.Root = &cobra.Command{Use: "wallfacer"}
	t.Cleanup(func() { cli.Root = previous })
	registerUpCommand("acct")

	out := captureStdout(t, func() {
		cli.Root.SetArgs([]string{"up", "env", "--poll", "0"})
		if err := cli.Root.Execute(); err != nil {
			t.Fatalf("up: %v", err)
		}
	})

	if !strings.Contains(out, "VM ready: vm1") {
		t.Errorf("output should report the ready VM:\n%s", out)
	}
	if !strings.Contains(out, "web             port 8081, http://localhost:8081") {
		t.Errorf("output should list the manifest's service on localhost:\n%s", out)
	}
	if strings.Contains(out, "https://") {
		t.Errorf("output should carry no public URL:\n%s", out)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = previous }()

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	_ = w.Close()
	return <-done
}
