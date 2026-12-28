package k8s_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"kks/internal/k8s"
)

func TestCatalogAPI(t *testing.T) {
	calls := 0
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/shop/secrets" || !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadataList") || r.URL.Query().Get("labelSelector") != "owner=helm" {
			t.Fatal(r.URL, r.Header.Get("Accept"))
		}
		body := `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","metadata":{"continue":"next"},"items":[{"metadata":{"name":"sh.helm.release.v1.web.v1","namespace":"shop","annotations":{"private":"hidden"},"labels":{"owner":"helm","name":"web","status":"deployed","version":"1"}},"data":{"secret":"hidden"}}]}`
		if calls > 1 {
			if r.URL.Query().Get("continue") != "next" {
				t.Fatal(r.URL)
			}
			body = `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	items, err := (k8s.ResourceType{Name: "Helm · Secret", API: "/api/v1", Resource: "secrets", Global: false}).List(t.Context(), k8s.NewClusterClient(k8s.Config{}, api, nil, ""), "shop")
	if err != nil || calls != 2 || len(items) != 1 || items[0].GetLabels()["name"] != "web" {
		t.Fatal(err, calls, items)
	}
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "hidden") {
		t.Fatal("泄漏密钥")
	}
}

func TestCatalogDenied(t *testing.T) {
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/apis/rbac.authorization.k8s.io/v1/clusterroles" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 403, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"kind":"Status","status":"Failure","code":403,"reason":"Forbidden"}`))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	_, err = (k8s.ResourceType{Name: "ClusterRole", API: "/apis/rbac.authorization.k8s.io/v1", Resource: "clusterroles", Global: true}).List(t.Context(), k8s.NewClusterClient(k8s.Config{}, api, nil, ""), "ignored")
	if err == nil {
		t.Fatal("权限错误不能当作空列表")
	}
}
