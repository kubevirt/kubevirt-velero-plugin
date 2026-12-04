package util

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func TestListPVCs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{
			name:   "returns matching PVCs",
			status: http.StatusOK,
			body:   `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","items":[{"metadata":{"name":"backend-pvc","namespace":"test-namespace"}}]}`,
		},
		{
			name:   "propagates API errors",
			status: http.StatusForbidden,
			body:   `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403,"message":"PVC listing is forbidden"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const selector = "test-label=test-value"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/namespaces/test-namespace/persistentvolumeclaims" {
					t.Errorf("unexpected request path: %s", r.URL.Path)
				}
				if got := r.URL.Query().Get("labelSelector"); got != selector {
					t.Errorf("expected label selector %q, got %q", selector, got)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if _, err := w.Write([]byte(tc.body)); err != nil {
					t.Errorf("write response: %v", err)
				}
			}))
			defer server.Close()

			configPath := filepath.Join(t.TempDir(), "kubeconfig")
			err := clientcmd.WriteToFile(clientcmdapi.Config{
				Clusters: map[string]*clientcmdapi.Cluster{
					"test": {Server: server.URL},
				},
				AuthInfos: map[string]*clientcmdapi.AuthInfo{
					"test": {},
				},
				Contexts: map[string]*clientcmdapi.Context{
					"test": {Cluster: "test", AuthInfo: "test"},
				},
				CurrentContext: "test",
			}, configPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("KUBECONFIG", configPath)

			pvcs, err := ListPVCs(selector, "test-namespace")
			if tc.status == http.StatusForbidden {
				if !apierrors.IsForbidden(err) {
					t.Fatalf("expected Forbidden, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if pvcs == nil || len(pvcs.Items) != 1 || pvcs.Items[0].Name != "backend-pvc" || pvcs.Items[0].Namespace != "test-namespace" {
				t.Fatalf("unexpected PVC list: %+v", pvcs)
			}
		})
	}
}
