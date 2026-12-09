package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type stubWorkloadOpsService struct {
	stubClusterService
}

func (s *stubWorkloadOpsService) ListWorkloadPods(context.Context, string, string, string, string, model.PodQuery) (model.RBACPage[model.PodItem], error) {
	return model.RBACPage[model.PodItem]{Items: []model.PodItem{{Name: "web-0", Namespace: "default"}}, Total: 1, Page: 1, PageSize: 50}, nil
}
func (s *stubWorkloadOpsService) ListWorkloadEvents(context.Context, string, string, string, string, model.EventQuery) (model.RBACPage[model.K8sEventItem], error) {
	return model.RBACPage[model.K8sEventItem]{Items: []model.K8sEventItem{{Name: "ev-1", Reason: "Started"}}, Total: 1, Page: 1, PageSize: 50}, nil
}
func (s *stubWorkloadOpsService) ListCronJobJobs(context.Context, string, string, string, model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error) {
	return model.RBACPage[model.WorkloadItem]{Items: []model.WorkloadItem{{Name: "cj-1", Kind: "jobs"}}, Total: 1, Page: 1, PageSize: 20}, nil
}
func (s *stubWorkloadOpsService) ListWorkloadRevisions(context.Context, string, string, string, string) ([]model.DeploymentRevisionItem, error) {
	return []model.DeploymentRevisionItem{{Revision: 1, Kind: "statefulsets"}}, nil
}
func (s *stubWorkloadOpsService) RollbackWorkload(context.Context, string, string, string, string, model.WorkloadRollbackInput) (model.WorkloadItem, error) {
	return model.WorkloadItem{Name: "pg", Kind: "statefulsets"}, nil
}
func (s *stubWorkloadOpsService) RerunJob(context.Context, string, string, string) (model.WorkloadItem, error) {
	return model.WorkloadItem{Name: "job-rerun-1", Kind: "jobs"}, nil
}
func (s *stubWorkloadOpsService) CleanupJobs(context.Context, string, string, model.JobCleanupInput) (model.JobCleanupResult, error) {
	return model.JobCleanupResult{DeletedCount: 2, DeletedJobs: []string{"j1", "j2"}}, nil
}
func (s *stubWorkloadOpsService) QuickUpdateWorkload(_ context.Context, _, ns, kind, name string, _ model.QuickUpdateWorkloadInput) (model.WorkloadDetail, error) {
	return model.WorkloadDetail{WorkloadItem: model.WorkloadItem{Name: name, Namespace: ns, Kind: kind}}, nil
}
func (s *stubWorkloadOpsService) GetWorkloadLogs(_ context.Context, _, ns, kind, name string, _ model.WorkloadLogsQuery) (model.WorkloadLogsResult, error) {
	return model.WorkloadLogsResult{Kind: kind, Name: name, Namespace: ns, TotalPods: 1, Content: "[web-0/app] ok\n"}, nil
}
func (s *stubWorkloadOpsService) EvictPod(_ context.Context, _, ns, podName string) (model.PodEvictResult, error) {
	return model.PodEvictResult{Namespace: ns, PodName: podName, Evicted: true}, nil
}
func (s *stubWorkloadOpsService) ForceDeletePod(context.Context, string, string, string) error {
	return nil
}
func (s *stubWorkloadOpsService) CreatePodEphemeralContainer(_ context.Context, _, ns, podName string, in model.EphemeralContainerInput) (model.PodDetail, error) {
	return model.PodDetail{PodItem: model.PodItem{Name: podName, Namespace: ns}, EphemeralContainers: []model.PodContainerStatus{{Name: "dbg", Image: in.Image, Ephemeral: true}}}, nil
}
func (s *stubWorkloadOpsService) PortForwardPod(_ context.Context, _, _, _ string, _ int, stream io.ReadWriteCloser) error {
	defer func() { _ = stream.Close() }()
	buf := make([]byte, 32)
	n, _ := stream.Read(buf)
	if n > 0 {
		_, _ = stream.Write([]byte("pf:" + string(buf[:n])))
	}
	return nil
}
func (s *stubWorkloadOpsService) ProbePodPortForwardHTTP(_ context.Context, _, _, _ string, in model.PortForwardHTTPInput) (model.PortForwardHTTPResponse, error) {
	return model.PortForwardHTTPResponse{StatusCode: 200, Body: "ok", Headers: map[string][]string{"X-Port": {"8080"}}, LatencyMs: 5}, nil
}
func (s *stubWorkloadOpsService) DownloadPodLogs(_ context.Context, _, _, pod string, _ model.PodLogsQuery, w io.Writer) (string, error) {
	_, err := w.Write([]byte("full-log-line\n"))
	return pod + "-app.log", err
}
func (s *stubWorkloadOpsService) MkdirPodFile(_ context.Context, _, _, _, _, dir string) (model.RemoteFileActionResult, error) {
	return model.RemoteFileActionResult{Path: dir}, nil
}
func (s *stubWorkloadOpsService) DeletePodFile(context.Context, string, string, string, string, string) error {
	return nil
}
func (s *stubWorkloadOpsService) RenamePodFile(_ context.Context, _, _, _, _, _, newPath string) (model.RemoteFileActionResult, error) {
	return model.RemoteFileActionResult{Path: newPath}, nil
}
func (s *stubWorkloadOpsService) ReadPodFile(_ context.Context, _, _, _, _, filePath string) (model.RemoteFileContent, error) {
	return model.RemoteFileContent{Path: filePath, Content: "hello", Size: 5}, nil
}
func (s *stubWorkloadOpsService) WritePodFile(_ context.Context, _, _, _, _, filePath, content string) (model.RemoteFileContent, error) {
	return model.RemoteFileContent{Path: filePath, Content: content, Size: int64(len(content))}, nil
}
func (s *stubWorkloadOpsService) ArchivePodDir(_ context.Context, _, _, _, _, _ string, w io.Writer) (string, error) {
	_, err := w.Write([]byte("tar-gz-bytes"))
	return "logs.tar.gz", err
}
func (s *stubWorkloadOpsService) MkdirNodeSSH(_ context.Context, _, _, dir string) (model.RemoteFileActionResult, error) {
	return model.RemoteFileActionResult{Path: dir}, nil
}
func (s *stubWorkloadOpsService) DeleteNodeSSHFile(context.Context, string, string, string) error {
	return nil
}
func (s *stubWorkloadOpsService) RenameNodeSSHFile(_ context.Context, _, _, _, newPath string) (model.RemoteFileActionResult, error) {
	return model.RemoteFileActionResult{Path: newPath}, nil
}
func (s *stubWorkloadOpsService) ReadNodeSSHFile(_ context.Context, _, _, filePath string) (model.RemoteFileContent, error) {
	return model.RemoteFileContent{Path: filePath, Content: "node-cfg", Size: 8}, nil
}
func (s *stubWorkloadOpsService) WriteNodeSSHFile(_ context.Context, _, _, filePath, content string) (model.RemoteFileContent, error) {
	return model.RemoteFileContent{Path: filePath, Content: content, Size: int64(len(content))}, nil
}
func (s *stubWorkloadOpsService) ArchiveNodeSSHDir(_ context.Context, _, _, _ string, w io.Writer) (string, error) {
	_, err := w.Write([]byte("node-tar-gz"))
	return "etc.tar.gz", err
}

func TestWorkloadOpsRoutesAndHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")
	noop := func(c *gin.Context) { c.Next() }
	svc := &stubWorkloadOpsService{}
	// ClusterHandler.Register wires RegisterWorkloadOpsRoutes alongside existing routes with zero Gin radix-tree conflicts
	NewClusterHandler(svc).Register(api, noop, func(string) gin.HandlerFunc { return noop })

	cid := "bd80bd99-2ddf-4046-9011-ea58fdfa15d6"
	ctx := context.Background()

	cases := []struct {
		method, path, body string
		wantCode           int
		wantSub            string
	}{
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/deployments/web/pods", "", 200, `"web-0"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/deployments/web/events", "", 200, `"Started"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/deployments/web/logs", "", 200, `[web-0/app]`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/cronjobs/nightly/jobs", "", 200, `"cj-1"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/deployments/web/jobs", "", 400, ""},
		{http.MethodPatch, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/deployments/web/quick-update", `{"replicas":3}`, 200, `"web"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/workloads/jobs/j1/rerun", "", 201, `"job-rerun-1"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/jobs/cleanup", `{"statuses":["completed"]}`, 200, `"deleted_count":2`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/evict", "", 200, `"evicted":true`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/force-delete", "", 200, `"deleted":true`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/ephemeral-containers", `{"image":"busybox"}`, 200, `"busybox"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/port-forward/http", `{"port":8080,"method":"GET","path":"/"}`, 200, `"status_code":200`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/logs/download", "", 200, `full-log-line`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/files/mkdir", `{"path":"/tmp/d"}`, 200, `"/tmp/d"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/files/rename", `{"old_path":"/tmp/a","new_path":"/tmp/b"}`, 200, `"/tmp/b"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/files/read?path=/tmp/b", "", 200, `"hello"`},
		{http.MethodPut, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/files/write", `{"path":"/tmp/b","content":"hi"}`, 200, `"hi"`},
		{http.MethodDelete, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/files?path=/tmp/b", "", 200, `"deleted":true`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/files/archive?path=/tmp", "", 200, `tar-gz-bytes`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/nodes/n1/ssh/files/mkdir", `{"path":"/opt/d"}`, 200, `"/opt/d"`},
		{http.MethodPost, "/api/v1/clusters/" + cid + "/nodes/n1/ssh/files/rename", `{"old_path":"/opt/a","new_path":"/opt/b"}`, 200, `"/opt/b"`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/nodes/n1/ssh/files/read?path=/opt/b", "", 200, `"node-cfg"`},
		{http.MethodPut, "/api/v1/clusters/" + cid + "/nodes/n1/ssh/files/write", `{"path":"/opt/b","content":"cfg"}`, 200, `"cfg"`},
		{http.MethodDelete, "/api/v1/clusters/" + cid + "/nodes/n1/ssh/files?path=/opt/b", "", 200, `"deleted":true`},
		{http.MethodGet, "/api/v1/clusters/" + cid + "/nodes/n1/ssh/files/archive?path=/etc", "", 200, `node-tar-gz`},
	}

	for _, tc := range cases {
		var bodyReader io.Reader
		if tc.body != "" {
			bodyReader = strings.NewReader(tc.body)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, tc.method, tc.path, bodyReader)
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		r.ServeHTTP(rec, req)
		if rec.Code != tc.wantCode {
			t.Fatalf("%s %s -> code %d, want %d (body=%s)", tc.method, tc.path, rec.Code, tc.wantCode, rec.Body.String())
		}
		if tc.wantSub != "" && !strings.Contains(rec.Body.String(), tc.wantSub) {
			t.Fatalf("%s %s -> body %q missing %q", tc.method, tc.path, rec.Body.String(), tc.wantSub)
		}
	}

	// WebSocket Port-Forward test
	srv := httptest.NewServer(r)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/clusters/" + cid + "/namespaces/default/pods/p1/port-forward?port=8080"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS port-forward dial failed: %v", err)
	}
	defer func() { _ = wsConn.Close() }()
	if err := wsConn.WriteMessage(websocket.BinaryMessage, []byte("hello")); err != nil {
		t.Fatalf("WS write failed: %v", err)
	}
	_, msg, err := wsConn.ReadMessage()
	if err != nil || string(msg) != "pf:hello" {
		t.Fatalf("expected 'pf:hello', got (%q, %v)", string(msg), err)
	}
}

func TestSanitizePodDownloadName(t *testing.T) {
	cases := map[string]string{
		"web-0":           "web-0",
		"":                "pod",
		".":               "pod",
		"..":              "pod",
		"\r\n":            "pod",
		"bad\"pod\nname":  "bad_podname",
		`bad"pod\name`:    "name",
		"...hidden-pod":   "hidden-pod",
		"/var/log/my-pod": "my-pod",
	}
	for in, want := range cases {
		if got := sanitizePodDownloadName(in); got != want {
			t.Fatalf("sanitizePodDownloadName(%q) = %q, want %q", in, got, want)
		}
	}
}
