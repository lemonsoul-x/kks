package deck_test

import (
	"io"
	"net/http"
	"path"
	"strings"

	"k8s.io/client-go/kubernetes/scheme"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	restfake "k8s.io/client-go/rest/fake"
)

// 通用资源目录直接发 REST 请求，测试时只返回页面断言需要的字段。
type catalogCore struct{ typedcore.CoreV1Interface }

func (catalogCore) RESTClient() rest.Interface {
	return &restfake.RESTClient{
		NegotiatedSerializer: scheme.Codecs.WithoutConversion(),
		Client: restfake.CreateHTTPClient(func(r *http.Request) (*http.Response, error) {
			item := `{"metadata":{"name":"api-gateway","namespace":"default"}}`
			switch path.Base(r.URL.Path) {
			case "secrets", "gateway-tls":
				item = `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"gateway-tls","namespace":"default"},"data":{"API_TOKEN":"dGVzdC10b2tlbg=="}}`
			case "statefulsets":
				item = `{"metadata":{"name":"payments-db","namespace":"default"},"spec":{"replicas":1}}`
			case "customresourcedefinitions":
				item = `{"metadata":{"name":"backups.test.example"},"spec":{"group":"test.example","names":{"kind":"Backup","plural":"backups"},"scope":"Namespaced","versions":[{"name":"v1","served":true}]}}`
			case "backups":
				item = `{"metadata":{"name":"daily-backup","namespace":"default"}}`
			}
			if r.URL.Query().Get("labelSelector") == "owner=helm" {
				item = `{"metadata":{"name":"sh.helm.release.v1.gateway.v1","namespace":"default","labels":{"owner":"helm","name":"gateway","version":"1","status":"deployed"}}}`
			}
			if r.URL.Query().Has("limit") {
				item = `{"apiVersion":"v1","kind":"List","items":[` + item + `]}`
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(item))}, nil
		}),
	}
}
