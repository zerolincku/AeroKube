package kubeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	restfake "k8s.io/client-go/rest/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestGetPodExtendedFieldsAndEphemeralContainer(t *testing.T) {
	now := metav1.NewTime(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	delTime := metav1.NewTime(time.Date(2026, 12, 1, 9, 5, 0, 0, time.UTC))

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "api-0",
			Namespace:         "prod",
			DeletionTimestamp: &delTime,
			Finalizers:        []string{"foregroundDeletion"},
		},
		Spec: corev1.PodSpec{
			ServiceAccountName: "api-sa",
			NodeSelector:       map[string]string{"zone": "az1"},
			Tolerations:        []corev1.Toleration{{Key: "gpu", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}},
			Volumes: []corev1.Volume{
				{Name: "data", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "api-pvc"}}},
			},
			InitContainers: []corev1.Container{
				{
					Name:  "init-db",
					Image: "busybox:1.36",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m")},
						Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("128Mi")},
					},
				},
			},
			Containers: []corev1.Container{
				{Name: "api", Image: "api:v1"},
			},
			EphemeralContainers: []corev1.EphemeralContainer{
				{EphemeralContainerCommon: corev1.EphemeralContainerCommon{Name: "dbg", Image: "alpine:3.20"}, TargetContainerName: "api"},
			},
		},
		Status: corev1.PodStatus{
			Phase:     corev1.PodRunning,
			StartTime: &now,
			PodIP:     "10.0.0.1",
			PodIPs:    []corev1.PodIP{{IP: "10.0.0.1"}, {IP: "fd00::1"}},
			HostIP:    "192.168.1.10",
			HostIPs:   []corev1.HostIP{{IP: "192.168.1.10"}},
			InitContainerStatuses: []corev1.ContainerStatus{
				{Name: "init-db", Ready: true, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, StartedAt: now}}},
			},
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name:         "api",
					Ready:        true,
					RestartCount: 1,
					ContainerID:  "containerd://abc123",
					State:        corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: now}},
					LastTerminationState: corev1.ContainerState{
						Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137, Signal: 9, StartedAt: now, FinishedAt: now},
					},
				},
			},
			EphemeralContainerStatuses: []corev1.ContainerStatus{
				{Name: "dbg", Ready: true, ContainerID: "containerd://dbg1", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: now}}},
			},
		},
	}

	client := fake.NewClientset(pod)
	detail, err := GetPod(context.Background(), client, "prod", "api-0")
	if err != nil {
		t.Fatalf("GetPod failed: %v", err)
	}
	if len(detail.PodIPs) != 2 || len(detail.HostIPs) != 1 || detail.StartTime == nil || detail.DeletionTimestamp == nil || len(detail.Finalizers) != 1 {
		t.Fatalf("unexpected pod metadata fields: %+v", detail)
	}
	if detail.ServiceAccountName != "api-sa" || detail.NodeSelector["zone"] != "az1" || len(detail.Tolerations) != 1 || len(detail.Volumes) != 1 {
		t.Fatalf("unexpected scheduling/volume fields: %+v", detail)
	}
	if detail.Containers[0].CPURequestMilli != 100 || detail.Containers[0].MemoryLimitBytes == 0 || detail.Containers[0].ExitCode == nil || *detail.Containers[0].ExitCode != 0 {
		t.Fatalf("expected init container resources and exit code, got %+v", detail.Containers[0])
	}
	if mainC := detail.Containers[1]; mainC.ContainerID != "containerd://abc123" || mainC.StartedAt == nil || mainC.LastTerminationState == nil || mainC.LastTerminationState.Reason != "OOMKilled" || mainC.LastTerminationState.ExitCode != 137 {
		t.Fatalf("unexpected main container status: %+v", mainC)
	}
	if len(detail.EphemeralContainers) != 1 || !detail.EphemeralContainers[0].Ephemeral || detail.EphemeralContainers[0].ContainerID != "containerd://dbg1" {
		t.Fatalf("unexpected ephemeral containers: %+v", detail.EphemeralContainers)
	}

	updated, err := CreatePodEphemeralContainer(context.Background(), client, "prod", "api-0", EphemeralContainerParams{
		Name:            "netshoot",
		Image:           "nicolaka/netshoot:latest",
		TargetContainer: "api",
		Command:         []string{"sh"},
		Stdin:           true,
		TTY:             true,
	})
	if err != nil {
		t.Fatalf("CreatePodEphemeralContainer failed: %v", err)
	}
	if len(updated.EphemeralContainers) != 2 || updated.EphemeralContainers[1].Name != "netshoot" {
		t.Fatalf("expected new ephemeral container netshoot, got %+v", updated.EphemeralContainers)
	}
}

func TestEvictForceDeleteAndApplyPodYAML(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "p1", Namespace: "default"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx:1.25"}}},
	}
	client := fake.NewClientset(pod)

	// Dry-run ApplyPodYAML
	var sawDryRun bool
	client.PrependReactor("update", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if ua, ok := action.(k8stesting.UpdateActionImpl); ok && len(ua.UpdateOptions.DryRun) > 0 && ua.UpdateOptions.DryRun[0] == metav1.DryRunAll {
			sawDryRun = true
		}
		return false, nil, nil
	})
	podYAML := `apiVersion: v1
kind: Pod
metadata:
  name: p1
  namespace: default
  labels:
    env: staging
spec:
  containers:
    - name: app
      image: nginx:1.25
`
	preview, err := ApplyPodYAML(context.Background(), client, "default", "p1", podYAML, true)
	if err != nil || !sawDryRun || preview.Labels["env"] != "staging" {
		t.Fatalf("unexpected ApplyPodYAML dry-run: preview=%+v sawDryRun=%v err=%v", preview, sawDryRun, err)
	}

	// EvictPod PDB 429
	client.PrependReactor("create", "pods/eviction", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ca := action.(k8stesting.CreateActionImpl)
		ev := ca.Object.(*policyv1.Eviction)
		if ev.Name == "blocked" {
			return true, nil, apierrors.NewTooManyRequests("Cannot evict pod as it would violate the pod's disruption budget.", 5)
		}
		return true, ev, nil
	})
	if err := EvictPod(context.Background(), client, "default", "p1"); err != nil {
		t.Fatalf("EvictPod failed: %v", err)
	}
	if err := EvictPod(context.Background(), client, "default", "blocked"); !apierrors.IsTooManyRequests(err) {
		t.Fatalf("expected TooManyRequests for blocked eviction, got %v", err)
	}

	// ForceDeletePod sets GracePeriodSeconds=0
	var gotGP *int64
	client.PrependReactor("delete", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		da := action.(k8stesting.DeleteActionImpl)
		gotGP = da.DeleteOptions.GracePeriodSeconds
		return false, nil, nil
	})
	if err := ForceDeletePod(context.Background(), client, "default", "p1"); err != nil {
		t.Fatalf("ForceDeletePod failed: %v", err)
	}
	if gotGP == nil || *gotGP != 0 {
		t.Fatalf("expected GracePeriodSeconds=0, got %v", gotGP)
	}
}

func TestDownloadPodLogsAndWorkloadLogs(t *testing.T) {
	bigPayload := strings.Repeat("L", (1<<20)+512) + "\nend-marker\n"
	httpClient := restfake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "/pods/p-a/log") {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(bigPayload))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("line-b1\nline-b2\n"))}, nil
	})
	restClient, err := kubernetes.NewForConfigAndClient(&rest.Config{Host: "https://127.0.0.1:6443"}, httpClient)
	if err != nil {
		t.Fatalf("NewForConfigAndClient failed: %v", err)
	}

	// Fake pods/deployment metadata via fake clientset? Wait: GetWorkloadLogs uses both AppsV1/CoreV1 list AND GetLogs.
	// Let's test DownloadPodLogs against restClient directly (using container="app" so it doesn't call Pods.Get):
	var buf bytes.Buffer
	_, cont, err := DownloadPodLogs(context.Background(), restClient, "default", "p-a", "app", false, true, nil, &buf)
	if err != nil || cont != "app" || buf.Len() != len(bigPayload) {
		t.Fatalf("expected full >1MB download (%d bytes), got %d bytes cont=%q err=%v", len(bigPayload), buf.Len(), cont, err)
	}

	// For GetWorkloadLogs, create a fake clientset and verify multi-pod prefixing
	depUID := types.UID("dep-logs")
	rsUID := types.UID("rs-logs")
	isCtrl := true
	fakeClient := fake.NewClientset(
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: depUID}},
		&appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "web-rs", Namespace: "default", UID: rsUID, OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "web", UID: depUID, Controller: &isCtrl}}}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-pod-1", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-rs", UID: rsUID, Controller: &isCtrl}}},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-pod-2", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-rs", UID: rsUID, Controller: &isCtrl}}},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}},
		},
	)
	wlLogs, err := GetWorkloadLogs(context.Background(), fakeClient, WorkloadKindDeployments, "default", "web", PodLogsParams{Container: "__all__", TailLines: 50})
	if err != nil || wlLogs.TotalPods != 2 || len(wlLogs.Items) != 2 {
		t.Fatalf("unexpected GetWorkloadLogs result: %+v err=%v", wlLogs, err)
	}
	if !strings.Contains(wlLogs.Content, "[web-pod-1/app]") || !strings.Contains(wlLogs.Content, "[web-pod-2/app]") {
		t.Fatalf("expected pod/container prefixes in aggregated logs, got %q", wlLogs.Content)
	}
}

type mockHTTPStream struct {
	io.Reader
	io.Writer
	hdr          http.Header
	closeFn      func() error
	closeWriteFn func() error
	closeOnce    sync.Once
}

func (s *mockHTTPStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		if s.closeFn != nil {
			err = s.closeFn()
		}
	})
	return err
}
func (s *mockHTTPStream) Reset() error        { return s.Close() }
func (s *mockHTTPStream) Headers() http.Header { return s.hdr }
func (s *mockHTTPStream) Identifier() uint32   { return 1 }

type mockHalfCloseStream struct {
	*mockHTTPStream
}

func (s *mockHalfCloseStream) CloseWrite() error {
	if s.closeWriteFn != nil {
		return s.closeWriteFn()
	}
	return nil
}

type mockPFConn struct {
	errStream  httpstream.Stream
	dataStream httpstream.Stream
}

func (c *mockPFConn) CreateStream(headers http.Header) (httpstream.Stream, error) {
	if headers.Get(corev1.StreamType) == corev1.StreamTypeError {
		return c.errStream, nil
	}
	return c.dataStream, nil
}
func (c *mockPFConn) Close() error                       { _ = c.dataStream.Close(); return nil }
func (c *mockPFConn) CloseChan() <-chan bool             { return make(chan bool) }
func (c *mockPFConn) SetIdleTimeout(time.Duration)       {}
func (c *mockPFConn) RemoveStreams(...httpstream.Stream) {}

type rwPipe struct {
	io.Reader
	io.WriteCloser
}

func (p rwPipe) Close() error { return p.WriteCloser.Close() }

func TestPortForwardTunnelAndHTTPProbe(t *testing.T) {
	// 1. Bidirectional tunnel test
	podR, clientW := io.Pipe()
	clientR, podW := io.Pipe()
	errR, errW := io.Pipe()
	_ = errW.Close()

	mockConn := &mockPFConn{
		errStream:  &mockHTTPStream{Reader: errR, Writer: io.Discard, closeFn: func() error { return nil }},
		dataStream: &mockHTTPStream{Reader: clientR, Writer: clientW, closeFn: func() error { _ = clientW.Close(); _ = clientR.Close(); return nil }},
	}
	// Pod echo server
	go func() {
		buf := make([]byte, 64)
		n, _ := podR.Read(buf)
		if n > 0 {
			_, _ = podW.Write([]byte("echo:" + string(buf[:n])))
		}
		_ = podW.Close()
	}()

	wsInR, wsInW := io.Pipe()
	var wsOut bytes.Buffer
	tunnelRW := struct {
		io.Reader
		io.Writer
		io.Closer
	}{
		Reader: wsInR,
		Writer: &wsOut,
		Closer: wsInW,
	}
	go func() {
		_, _ = wsInW.Write([]byte("ping"))
		_ = wsInW.Close()
	}()

	if err := portForwardWithDialer(context.Background(), func(context.Context) (httpstream.Connection, error) {
		return mockConn, nil
	}, 8080, tunnelRW); err != nil {
		t.Fatalf("portForwardWithDialer failed: %v", err)
	}
	if wsOut.String() != "echo:ping" {
		t.Fatalf("expected 'echo:ping', got %q", wsOut.String())
	}

	// 1b. Half-close + pod closes first while rw stays open
	hcPodR, hcClientW := io.Pipe()
	hcClientR, hcPodW := io.Pipe()
	hcErrR, hcErrW := io.Pipe()
	_ = hcErrW.Close()
	hcConn := &mockPFConn{
		errStream: &mockHTTPStream{Reader: hcErrR, Writer: io.Discard},
		dataStream: &mockHalfCloseStream{mockHTTPStream: &mockHTTPStream{
			Reader:       hcClientR,
			Writer:       hcClientW,
			closeWriteFn: func() error { return hcClientW.Close() },
			closeFn:      func() error { _ = hcClientW.Close(); _ = hcClientR.Close(); return nil },
		}},
	}
	go func() {
		all, _ := io.ReadAll(hcPodR)
		_, _ = hcPodW.Write([]byte("hc:" + string(all)))
		_ = hcPodW.Close()
	}()
	hcInR, hcInW := io.Pipe()
	var hcOut bytes.Buffer
	hcRW := struct {
		io.Reader
		io.Writer
		io.Closer
	}{Reader: hcInR, Writer: &hcOut, Closer: hcInW}
	go func() {
		_, _ = hcInW.Write([]byte("hello"))
		_ = hcInW.Close()
	}()
	if err := portForwardWithDialer(context.Background(), func(context.Context) (httpstream.Connection, error) {
		return hcConn, nil
	}, 8080, hcRW); err != nil {
		t.Fatalf("half-close portForwardWithDialer failed: %v", err)
	}
	if hcOut.String() != "hc:hello" {
		t.Fatalf("expected 'hc:hello', got %q", hcOut.String())
	}

	// 1c. Pod closes dataStream first while rw is still open (no CloseWrite on rw)
	pfPodR, pfClientW := io.Pipe()
	pfClientR, pfPodW := io.Pipe()
	pfErrR, pfErrW := io.Pipe()
	_ = pfErrW.Close()
	pfConn := &mockPFConn{
		errStream:  &mockHTTPStream{Reader: pfErrR, Writer: io.Discard},
		dataStream: &mockHTTPStream{Reader: pfClientR, Writer: pfClientW, closeFn: func() error { _ = pfClientW.Close(); _ = pfClientR.Close(); return nil }},
	}
	go func() {
		buf := make([]byte, 16)
		_, _ = pfPodR.Read(buf)
		_, _ = pfPodW.Write([]byte("bye"))
		_ = pfPodW.Close()
	}()
	pfInR, pfInW := io.Pipe()
	var pfOut bytes.Buffer
	pfRW := struct {
		io.Reader
		io.Writer
		io.Closer
	}{Reader: pfInR, Writer: &pfOut, Closer: pfInW}
	go func() {
		_, _ = pfInW.Write([]byte("hi"))
		// Intentionally do NOT close pfInW — pod closes first
	}()
	if err := portForwardWithDialer(context.Background(), func(context.Context) (httpstream.Connection, error) {
		return pfConn, nil
	}, 8080, pfRW); err != nil {
		t.Fatalf("pod-close-first portForwardWithDialer failed: %v", err)
	}
	if pfOut.String() != "bye" {
		t.Fatalf("expected 'bye', got %q", pfOut.String())
	}

	// 2. HTTP probe over SPDY stream
	httpPodR, httpClientW := io.Pipe()
	httpClientR, httpPodW := io.Pipe()
	httpErrR, httpErrW := io.Pipe()
	_ = httpErrW.Close()

	httpConn := &mockPFConn{
		errStream:  &mockHTTPStream{Reader: httpErrR, Writer: io.Discard, closeFn: func() error { return nil }},
		dataStream: &mockHTTPStream{Reader: httpClientR, Writer: httpClientW, closeFn: func() error { _ = httpClientW.Close(); _ = httpClientR.Close(); return nil }},
	}
	go func() {
		buf := make([]byte, 2048)
		_, _ = httpPodR.Read(buf)
		_, _ = httpPodW.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 11\r\nConnection: close\r\n\r\n{\"ok\":true}"))
		_ = httpPodW.Close()
	}()

	res, err := probePodPortForwardHTTPWithDialer(context.Background(), func(context.Context) (httpstream.Connection, error) {
		return httpConn, nil
	}, PortForwardHTTPParams{Port: 8080, Method: "GET", Path: "/healthz"})
	if err != nil {
		t.Fatalf("probePodPortForwardHTTPWithDialer failed: %v", err)
	}
	if res.StatusCode != 200 || res.Body != `{"ok":true}` || len(res.Headers["Content-Type"]) == 0 {
		t.Fatalf("unexpected HTTP probe result: %+v", res)
	}
	_ = schema.GroupVersionResource{}
	_ = errors.New("")
}

func TestPodFileOpsValidation(t *testing.T) {
	ctx := context.Background()
	cfg := &rest.Config{Host: "https://127.0.0.1:6443"}
	client := fake.NewClientset()

	if _, err := MkdirPodFile(ctx, cfg, client, "INVALID!", "p1", "app", "/tmp/a"); !errors.Is(err, ErrInvalidNamespaceName) {
		t.Fatalf("expected ErrInvalidNamespaceName, got %v", err)
	}
	if _, err := MkdirPodFile(ctx, cfg, client, "default", "p1", "app", ""); err == nil {
		t.Fatal("expected empty dir path to fail")
	}
	if err := DeletePodFile(ctx, cfg, client, "default", "p1", "app", "/"); err == nil {
		t.Fatal("expected DeletePodFile('/') to fail")
	}
	if _, err := RenamePodFile(ctx, cfg, client, "default", "p1", "app", "/tmp/a", "/"); err == nil {
		t.Fatal("expected RenamePodFile to '/' to fail")
	}
	if _, err := ReadPodFile(ctx, cfg, client, "default", "p1", "app", "/"); err == nil {
		t.Fatal("expected ReadPodFile('/') to fail")
	}
	if _, err := WritePodFile(ctx, cfg, client, "default", "p1", "app", "/tmp/big", strings.Repeat("x", maxRemoteTextFileBytes+1)); err == nil {
		t.Fatal("expected WritePodFile > 1MiB to fail")
	}
	if _, err := ArchivePodDir(ctx, cfg, client, "default", "p1", "app", "", &bytes.Buffer{}); err == nil {
		t.Fatal("expected ArchivePodDir empty path to fail")
	}
}

func TestGetPodLogsAllContainers(t *testing.T) {
	podJSON, err := json.Marshal(&corev1.Pod{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Name: "multi-pod", Namespace: "default"},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{Name: "app", Image: "nginx:1.27"},
				{Name: "sidecar", Image: "envoy:1.30"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	httpClient := restfake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/pods/multi-pod/log") {
			cName := req.URL.Query().Get("container")
			body := "unknown\n"
			if cName == "app" {
				body = "app-line-1\napp-line-2\n"
			} else if cName == "sidecar" {
				body = "sidecar-ready\n"
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/plain"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(podJSON)),
		}, nil
	})
	client, err := kubernetes.NewForConfigAndClient(&rest.Config{Host: "https://127.0.0.1:6443"}, httpClient)
	if err != nil {
		t.Fatalf("NewForConfigAndClient failed: %v", err)
	}

	since := int64(300)
	res, err := GetPodLogs(context.Background(), client, "default", "multi-pod", PodLogsParams{
		Container:    "__all__",
		TailLines:    100,
		Timestamps:   true,
		SinceSeconds: &since,
	})
	if err != nil {
		t.Fatalf("GetPodLogs(__all__) failed: %v", err)
	}
	if res.Container != "__all__" || res.TailLines != 100 {
		t.Fatalf("unexpected result metadata: %+v", res)
	}
	want := "[app] app-line-1\n[app] app-line-2\n[sidecar] sidecar-ready\n"
	if res.Content != want {
		t.Fatalf("unexpected aggregated content:\ngot:  %q\nwant: %q", res.Content, want)
	}

	// Empty container still defaults to first container without __all__ prefixing
	single, err := GetPodLogs(context.Background(), client, "default", "multi-pod", PodLogsParams{})
	if err != nil || single.Container != "app" || single.Content != "app-line-1\napp-line-2\n" {
		t.Fatalf("expected empty container to default to first container 'app', got %+v err=%v", single, err)
	}
}
