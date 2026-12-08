package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	extapi "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	acmetest "github.com/cert-manager/cert-manager/test/acme"
)

func useHostupTestServer(t *testing.T, handler http.Handler) {
	t.Helper()

	server := httptest.NewServer(handler)
	oldBase := hostupAPIBase
	oldClient := hostupHTTPClient

	hostupAPIBase = server.URL
	hostupHTTPClient = server.Client()

	t.Cleanup(func() {
		hostupAPIBase = oldBase
		hostupHTTPClient = oldClient
		server.Close()
	})
}

func TestCreateTXTRecordCreatesWhenMissing(t *testing.T) {
	var posted createRecordRequest
	useHostupTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("unexpected authorization header: %q", r.Header.Get("Authorization"))
		}

		switch r.Method {
		case http.MethodGet:
			if r.URL.Path != "/dns-zones/zone_123/records" {
				t.Fatalf("unexpected GET path: %s", r.URL.Path)
			}
			if r.URL.Query().Get("type") != "TXT" || r.URL.Query().Get("name") != "_acme-challenge" {
				t.Fatalf("unexpected GET query: %s", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"records":[]}`))
		case http.MethodPost:
			if r.URL.Path != "/dns-zones/zone_123/records" {
				t.Fatalf("unexpected POST path: %s", r.URL.Path)
			}
			if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
				t.Fatalf("decode posted body: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
		default:
			t.Fatalf("unexpected method: %s", r.Method)
		}
	}))

	if err := createTXTRecord(log, "token", "zone_123", "_acme-challenge", "txt-value"); err != nil {
		t.Fatalf("createTXTRecord returned error: %v", err)
	}

	expected := createRecordRequest{Type: "TXT", Name: "_acme-challenge", Value: "txt-value", TTL: 60}
	if posted != expected {
		t.Fatalf("posted body mismatch: got %#v want %#v", posted, expected)
	}
}

func TestCreateTXTRecordSkipsExistingExactValue(t *testing.T) {
	postCount := 0
	useHostupTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"records":[{"id":"rec_1","type":"TXT","name":"_acme-challenge.example.com","value":"txt-value"}]}`))
		case http.MethodPost:
			postCount++
			w.WriteHeader(http.StatusCreated)
		default:
			t.Fatalf("unexpected method: %s", r.Method)
		}
	}))

	if err := createTXTRecord(log, "token", "zone_123", "_acme-challenge", "txt-value"); err != nil {
		t.Fatalf("createTXTRecord returned error: %v", err)
	}
	if postCount != 0 {
		t.Fatalf("expected no POST for existing value, got %d", postCount)
	}
}

func TestDeleteTXTRecordDeletesAllMatchingExactValues(t *testing.T) {
	var deleted []string
	useHostupTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"records":[{"id":"rec_1","type":"TXT","name":"_acme-challenge.example.com","value":"txt-value"},{"id":"rec_2","type":"TXT","name":"_acme-challenge.example.com","value":"other-value"},{"id":"rec_3","type":"TXT","name":"_acme-challenge.example.com","value":"txt-value"}]}`))
		case http.MethodDelete:
			deleted = append(deleted, filepath.Base(r.URL.Path))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected method: %s", r.Method)
		}
	}))

	if err := deleteTXTRecord(log, "token", "zone_123", "_acme-challenge", "txt-value"); err != nil {
		t.Fatalf("deleteTXTRecord returned error: %v", err)
	}

	expected := []string{"rec_1", "rec_3"}
	if !reflect.DeepEqual(deleted, expected) {
		t.Fatalf("deleted record IDs mismatch: got %#v want %#v", deleted, expected)
	}
}

func TestLoadConfigRequiresSecretSelectors(t *testing.T) {
	if _, err := loadConfig(nil); err == nil {
		t.Fatal("expected nil config to fail")
	}
}

func TestLoadConfigRequiresKind(t *testing.T) {
	cfg := &extapi.JSON{Raw: []byte(`{
		"apiKeyRef": {"name": "s", "key": "k"},
		"zoneIDRef": {"kind": "Secret", "name": "s", "key": "k"}
	}`)}
	if _, err := loadConfig(cfg); err == nil {
		t.Fatal("expected missing apiKeyRef.kind to fail")
	}
}

// TestBuildMetadataDefaults verifies the link-time stamped defaults: a
// build without -ldflags -X reports as a dev build, not an empty one.
// (The release workflow and make build stamp real values; Initialize
// logs them — see the log line in main.go.)
func TestBuildMetadataDefaults(t *testing.T) {
	if version != "dev" {
		t.Fatalf("default version = %q, want dev", version)
	}
	if revision != "unknown" {
		t.Fatalf("default revision = %q, want unknown", revision)
	}
	if created != "" {
		t.Fatalf("default created = %q, want empty", created)
	}
}

// newSolverWithClient returns a solver initialized and wired to the provided client.
func newSolverWithClient(t *testing.T, client kubernetes.Interface) *customDNSProviderSolver {
	t.Helper()
	solver := &customDNSProviderSolver{}
	if err := solver.Initialize(&rest.Config{}, nil); err != nil {
		t.Fatalf("Initialize returned error: %v", err)
	}
	solver.client = client
	return solver
}

func TestGetDataFromSecret(t *testing.T) {
	fakeClient := fake.NewSimpleClientset(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "default"},
		Data:       map[string][]byte{"apiKey": []byte("secret-key")},
	})
	solver := newSolverWithClient(t, fakeClient)

	data, err := solver.getData(localObjectRef{
		TypedLocalObjectReference: corev1.TypedLocalObjectReference{Kind: "Secret", Name: "creds"},
		Key:                       "apiKey",
	}, "default")
	if err != nil {
		t.Fatalf("getData returned error: %v", err)
	}
	if string(data) != "secret-key" {
		t.Fatalf("expected secret-key, got %s", data)
	}
}

func TestGetDataFromConfigMap(t *testing.T) {
	fakeClient := fake.NewSimpleClientset(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "default"},
		Data:       map[string]string{"apiKey": "cm-key"},
	})
	solver := newSolverWithClient(t, fakeClient)

	data, err := solver.getData(localObjectRef{
		TypedLocalObjectReference: corev1.TypedLocalObjectReference{Kind: "ConfigMap", Name: "creds"},
		Key:                       "apiKey",
	}, "default")
	if err != nil {
		t.Fatalf("getData returned error: %v", err)
	}
	if string(data) != "cm-key" {
		t.Fatalf("expected cm-key, got %s", data)
	}
}

func TestGetDataUnsupportedKind(t *testing.T) {
	solver := newSolverWithClient(t, fake.NewSimpleClientset())

	_, err := solver.getData(localObjectRef{
		TypedLocalObjectReference: corev1.TypedLocalObjectReference{Kind: "Pod", Name: "x"},
		Key:                       "y",
	}, "default")
	if err == nil {
		t.Fatal("expected error for unsupported kind")
	}
}

func TestRunsSuite(t *testing.T) {
	apiKey := os.Getenv("TEST_HOSTUP_API_KEY")
	zoneID := os.Getenv("TEST_HOSTUP_ZONE_ID")
	zone := os.Getenv("TEST_ZONE_NAME")

	if apiKey == "" || zoneID == "" || zone == "" {
		t.Skip("TEST_HOSTUP_API_KEY, TEST_HOSTUP_ZONE_ID, and TEST_ZONE_NAME must be set")
	}

	dir := t.TempDir()

	// The fixture reads config.json from the manifest path as the solver
	// config and applies the sibling secret.yaml to the test namespace.
	// Reuse the canonical solver config from testdata rather than a second
	// inline copy, and write the credentials secret built from the env vars.
	configJSON, err := os.ReadFile(filepath.Join("testdata", "hostup", "config.json"))
	if err != nil {
		t.Fatalf("failed to read testdata/hostup/config.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), configJSON, 0644); err != nil {
		t.Fatal(err)
	}

	secretManifest := fmt.Sprintf(`apiVersion: v1
kind: Secret
metadata:
  name: hostup-credentials
type: Opaque
data:
  apiKey: %s
  zoneId: %s
`, base64.StdEncoding.EncodeToString([]byte(apiKey)), base64.StdEncoding.EncodeToString([]byte(zoneID)))
	if err := os.WriteFile(filepath.Join(dir, "secret.yaml"), []byte(secretManifest), 0644); err != nil {
		t.Fatal(err)
	}

	fixture := acmetest.NewFixture(&customDNSProviderSolver{},
		acmetest.SetResolvedZone(zone),
		acmetest.SetAllowAmbientCredentials(false),
		acmetest.SetManifestPath(dir),
	)
	fixture.RunBasic(t)
	fixture.RunExtended(t)
}
