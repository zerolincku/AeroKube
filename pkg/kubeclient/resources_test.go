package kubeclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestWorkloadOperationsAndValidation(t *testing.T) {
	t.Parallel()

	replicas := int32(2)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "web-api",
			Namespace:  "prod",
			Generation: 2,
			Labels:     map[string]string{"app": "web-api"},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web-api"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web-api"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "api", Image: "ghcr.io/aero/api:v1"}},
				},
			},
		},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: 2,
			Replicas:           2,
			ReadyReplicas:      2,
			UpdatedReplicas:    2,
			AvailableReplicas:  2,
		},
	}

	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "node-agent", Namespace: "prod"},
		Spec: appsv1.DaemonSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "agent"}},
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "agent", Image: "busybox"}}},
			},
		},
		Status: appsv1.DaemonSetStatus{
			DesiredNumberScheduled: 3,
			NumberReady:            3,
			UpdatedNumberScheduled: 3,
		},
	}

	client := fake.NewClientset(deploy, ds)
	// client-go fake clientset 需要处理 scale subresource
	var currentReplicas int32 = 2
	client.PrependReactor("get", "deployments", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "scale" {
			return false, nil, nil
		}
		return true, &autoscalingv1.Scale{
			ObjectMeta: metav1.ObjectMeta{Name: "web-api", Namespace: "prod"},
			Spec:       autoscalingv1.ScaleSpec{Replicas: currentReplicas},
		}, nil
	})
	client.PrependReactor("update", "deployments", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if action.GetSubresource() != "scale" {
			return false, nil, nil
		}
		upd := action.(k8stesting.UpdateAction).GetObject().(*autoscalingv1.Scale)
		currentReplicas = upd.Spec.Replicas
		obj, err := client.Tracker().Get(appsv1.SchemeGroupVersion.WithResource("deployments"), "prod", "web-api")
		if err != nil {
			return true, nil, err
		}
		d := obj.(*appsv1.Deployment).DeepCopy()
		d.Spec.Replicas = &currentReplicas
		if err := client.Tracker().Update(appsv1.SchemeGroupVersion.WithResource("deployments"), d, "prod"); err != nil {
			return true, nil, err
		}
		return true, upd, nil
	})

	items, err := ListWorkloads(context.Background(), client, WorkloadKindDeployments, "prod")
	if err != nil {
		t.Fatalf("ListWorkloads failed: %v", err)
	}
	if len(items) != 1 || items[0].Status != "Running" || items[0].Selector != "app=web-api" {
		t.Fatalf("unexpected deployment summary: %+v", items)
	}

	scaled, err := ScaleWorkload(context.Background(), client, WorkloadKindDeployments, "prod", "web-api", 4)
	if err != nil {
		t.Fatalf("ScaleWorkload failed: %v", err)
	}
	if scaled.DesiredReplicas != 4 {
		t.Fatalf("expected 4 replicas, got %d", scaled.DesiredReplicas)
	}

	if _, err := ScaleWorkload(context.Background(), client, WorkloadKindDaemonSets, "prod", "node-agent", 1); !errors.Is(err, ErrScaleUnsupported) {
		t.Fatalf("expected ErrScaleUnsupported for daemonset, got %v", err)
	}

	restarted, err := RestartWorkload(context.Background(), client, WorkloadKindDeployments, "prod", "web-api")
	if err != nil {
		t.Fatalf("RestartWorkload failed: %v", err)
	}
	if restarted.RestartedAt == "" {
		t.Fatalf("expected restartedAt annotation to be populated")
	}
}

func TestPodStatusesEventsAndSecretMasking(t *testing.T) {
	t.Parallel()

	now := metav1.NewTime(time.Now().Add(-5 * time.Minute))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "api-pod-1",
			Namespace:         "prod",
			CreationTimestamp: now,
			Labels:            map[string]string{"app": "web-api"},
		},
		Spec: corev1.PodSpec{
			NodeName: "node-1",
			Containers: []corev1.Container{
				{Name: "app", Image: "nginx:1.27"},
			},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			PodIP: "10.244.1.12",
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name:         "app",
					Ready:        false,
					RestartCount: 4,
					State: corev1.ContainerState{
						Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"},
					},
				},
			},
		},
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web-api", Namespace: "prod"},
		Spec: corev1.ServiceSpec{
			Type:      corev1.ServiceTypeClusterIP,
			ClusterIP: "10.96.1.20",
			Ports: []corev1.ServicePort{
				{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080), Protocol: corev1.ProtocolTCP},
			},
			Selector: map[string]string{"app": "web-api"},
		},
	}
	node1 := "node-1"
	ep := &corev1.Endpoints{ //nolint:staticcheck // intentionally tests legacy Endpoints fallback
		ObjectMeta: metav1.ObjectMeta{Name: "web-api", Namespace: "prod"},
		Subsets: []corev1.EndpointSubset{ //nolint:staticcheck // intentionally tests legacy Endpoints fallback
			{Addresses: []corev1.EndpointAddress{{IP: "10.244.1.12", NodeName: &node1}}},
		},
	}

	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "db-creds",
			Namespace: "prod",
			Annotations: map[string]string{
				corev1.LastAppliedConfigAnnotation: `{"data":{"password":"c2VjcmV0"}}`,
			},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			"password": []byte("super-secret-value"),
		},
	}

	ev := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "api-pod-1.ev", Namespace: "prod"},
		Type:           corev1.EventTypeWarning,
		Reason:         "BackOff",
		Message:        "Back-off restarting failed container",
		Count:          3,
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "api-pod-1"},
		LastTimestamp:  now,
	}

	client := fake.NewClientset(pod, svc, ep, sec, ev)

	pods, err := ListPods(context.Background(), client, "prod", "app=web-api")
	if err != nil {
		t.Fatalf("ListPods failed: %v", err)
	}
	if len(pods) != 1 || pods[0].Status != "CrashLoopBackOff" || pods[0].Restarts != 4 {
		t.Fatalf("unexpected pod summary: %+v", pods)
	}

	events, err := ListEvents(context.Background(), client, "prod", "Pod", "api-pod-1")
	if err != nil {
		t.Fatalf("ListEvents failed: %v", err)
	}
	if len(events) != 1 || events[0].Reason != "BackOff" || events[0].Count != 3 {
		t.Fatalf("unexpected events: %+v", events)
	}

	svcDetail, err := GetService(context.Background(), client, "prod", "web-api")
	if err != nil {
		t.Fatalf("GetService failed: %v", err)
	}
	if len(svcDetail.Endpoints) != 1 || svcDetail.Endpoints[0].IP != "10.244.1.12" {
		t.Fatalf("expected endpoints in service detail: %+v", svcDetail.Endpoints)
	}

	maskedSecret, err := GetSecretMasked(context.Background(), client, "prod", "db-creds")
	if err != nil {
		t.Fatalf("GetSecretMasked failed: %v", err)
	}
	if strings.Contains(maskedSecret.YAML, "super-secret-value") || strings.Contains(maskedSecret.YAML, "c2VjcmV0") {
		t.Fatalf("masked secret YAML leaked raw secret content: %s", maskedSecret.YAML)
	}
	if !strings.Contains(maskedSecret.YAML, secretRedactedValue) {
		t.Fatalf("expected redacted marker in masked secret YAML")
	}

	revealed, err := RevealSecretValues(context.Background(), client, "prod", "db-creds")
	if err != nil {
		t.Fatalf("RevealSecretValues failed: %v", err)
	}
	if len(revealed.Entries) != 1 || revealed.Entries[0].Value != "super-secret-value" {
		t.Fatalf("unexpected revealed entries: %+v", revealed.Entries)
	}
}

func TestListAcrossAllNamespaces(t *testing.T) {
	t.Parallel()

	replicas := int32(1)
	client := fake.NewClientset(
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "app-a", Namespace: "default"},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "a"}},
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "nginx"}}}},
			},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "coredns", Namespace: "kube-system"},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "coredns"}},
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "coredns"}}}},
			},
		},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "pod-a", Namespace: "default"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "pod-b", Namespace: "kube-system"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}},
		&corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "ev-a", Namespace: "default"}, Type: "Normal", Reason: "Scheduled"},
		&corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "ev-b", Namespace: "kube-system"}, Type: "Warning", Reason: "Failed"},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "svc-a", Namespace: "default"}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "svc-b", Namespace: "kube-system"}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cm-a", Namespace: "default"}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "cm-b", Namespace: "kube-system"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sec-a", Namespace: "default"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "sec-b", Namespace: "kube-system"}},
	)

	workloads, err := ListWorkloads(context.Background(), client, WorkloadKindDeployments, AllNamespaces)
	if err != nil || len(workloads) != 2 {
		t.Fatalf("expected 2 workloads across all namespaces, got len=%d err=%v", len(workloads), err)
	}
	pods, err := ListPods(context.Background(), client, AllNamespaces, "")
	if err != nil || len(pods) != 2 {
		t.Fatalf("expected 2 pods across all namespaces, got len=%d err=%v", len(pods), err)
	}
	events, err := ListEvents(context.Background(), client, AllNamespaces, "", "")
	if err != nil || len(events) != 2 {
		t.Fatalf("expected 2 events across all namespaces, got len=%d err=%v", len(events), err)
	}
	services, err := ListServices(context.Background(), client, AllNamespaces)
	if err != nil || len(services) != 2 {
		t.Fatalf("expected 2 services across all namespaces, got len=%d err=%v", len(services), err)
	}
	cms, err := ListConfigMaps(context.Background(), client, AllNamespaces)
	if err != nil || len(cms) != 2 {
		t.Fatalf("expected 2 configmaps across all namespaces, got len=%d err=%v", len(cms), err)
	}
	secs, err := ListSecrets(context.Background(), client, AllNamespaces)
	if err != nil || len(secs) != 2 {
		t.Fatalf("expected 2 secrets across all namespaces, got len=%d err=%v", len(secs), err)
	}

	if _, err := GetService(context.Background(), client, AllNamespaces, "svc-a"); !errors.Is(err, ErrInvalidNamespaceName) {
		t.Fatalf("expected ErrInvalidNamespaceName for single-item lookup with _all, got %v", err)
	}
	if _, err := GetSecretMasked(context.Background(), client, AllNamespaces, "sec-a"); !errors.Is(err, ErrInvalidNamespaceName) {
		t.Fatalf("expected ErrInvalidNamespaceName for secret lookup with _all, got %v", err)
	}
}

func TestKubeSphereWorkloadAndPodSemantics(t *testing.T) {
	t.Parallel()

	one := int32(1)
	zero := int32(0)
	started := true
	ready := true
	always := corev1.ContainerRestartPolicyAlways

	pausedStopped := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "paused-stopped", Namespace: "prod", Generation: 2},
		Spec: appsv1.DeploymentSpec{
			Replicas: &zero,
			Paused:   true,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "p"}},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "nginx"}}}},
		},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 0},
	}
	staleFailUpdating := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "recovering", Namespace: "prod", Generation: 3},
		Spec: appsv1.DeploymentSpec{
			Replicas: &one,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "r"}},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "nginx"}}}},
		},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: 2,
			Conditions: []appsv1.DeploymentCondition{
				{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"},
			},
		},
	}
	pausedActive := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "paused-live", Namespace: "prod", Generation: 1},
		Spec: appsv1.DeploymentSpec{
			Replicas: &one,
			Paused:   true,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "l"}},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "nginx"}}}},
		},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, ReadyReplicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
	}

	onDeleteSTS := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "pg-cluster", Namespace: "prod", Generation: 2},
		Spec: appsv1.StatefulSetSpec{
			Replicas:       &one,
			UpdateStrategy: appsv1.StatefulSetUpdateStrategy{Type: appsv1.OnDeleteStatefulSetStrategyType},
			Selector:       &metav1.LabelSelector{MatchLabels: map[string]string{"app": "pg"}},
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{{Name: "init-perm", Image: "busybox"}},
					Containers:     []corev1.Container{{Name: "postgres", Image: "postgres:16"}},
				},
			},
		},
		Status: appsv1.StatefulSetStatus{
			ObservedGeneration: 2,
			Replicas:           1,
			ReadyReplicas:      1,
			UpdatedReplicas:    0,
		},
	}

	unsyncedDS := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "unsynced-ds", Namespace: "prod", Generation: 1},
		Status:     appsv1.DaemonSetStatus{ObservedGeneration: 0, DesiredNumberScheduled: 0},
	}
	stoppedDS := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "unmatched-ds", Namespace: "prod", Generation: 1},
		Status:     appsv1.DaemonSetStatus{ObservedGeneration: 1, DesiredNumberScheduled: 0, CurrentNumberScheduled: 0},
	}

	sidecarPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "mesh-pod", Namespace: "prod"},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "envoy-sidecar", Image: "envoy:v1", RestartPolicy: &always}},
			Containers:     []corev1.Container{{Name: "app", Image: "app:v1"}},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			InitContainerStatuses: []corev1.ContainerStatus{
				{Name: "envoy-sidecar", Ready: true, Started: &started, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
			},
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
			},
		},
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "es-only-svc", Namespace: "prod"},
		Spec:       corev1.ServiceSpec{ClusterIP: "10.96.0.50"},
	}
	epSlice := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "es-only-svc-abc",
			Namespace: "prod",
			Labels:    map[string]string{"kubernetes.io/service-name": "es-only-svc"},
		},
		AddressType: discoveryv1.AddressTypeIPv4,
		Endpoints: []discoveryv1.Endpoint{
			{
				Addresses:  []string{"10.244.2.9"},
				Conditions: discoveryv1.EndpointConditions{Ready: &ready},
				TargetRef:  &corev1.ObjectReference{Kind: "Pod", Name: "mesh-pod"},
			},
		},
	}

	client := fake.NewClientset(pausedStopped, staleFailUpdating, pausedActive, onDeleteSTS, unsyncedDS, stoppedDS, sidecarPod, svc, epSlice)

	deploys, err := ListWorkloads(context.Background(), client, WorkloadKindDeployments, "prod")
	if err != nil {
		t.Fatalf("ListWorkloads failed: %v", err)
	}
	statusByName := make(map[string]string)
	for _, w := range deploys {
		statusByName[w.Name] = w.Status
	}
	if statusByName["paused-stopped"] != "Stopped" {
		t.Fatalf("expected Stopped for 0-replica paused deployment, got %q", statusByName["paused-stopped"])
	}
	if statusByName["recovering"] != "Updating" {
		t.Fatalf("expected Updating while ObservedGeneration < Generation, got %q", statusByName["recovering"])
	}
	if statusByName["paused-live"] != "Paused" {
		t.Fatalf("expected Paused for active paused deployment, got %q", statusByName["paused-live"])
	}

	if _, err := RestartWorkload(context.Background(), client, WorkloadKindDeployments, "prod", "paused-live"); !errors.Is(err, ErrRestartPausedDeployment) {
		t.Fatalf("expected ErrRestartPausedDeployment, got %v", err)
	}

	stsDetail, err := GetWorkload(context.Background(), client, WorkloadKindStatefulSets, "prod", "pg-cluster")
	if err != nil {
		t.Fatalf("GetWorkload StatefulSet failed: %v", err)
	}
	if stsDetail.Status != "Running" {
		t.Fatalf("expected Running for OnDelete StatefulSet, got %q", stsDetail.Status)
	}
	if len(stsDetail.Containers) != 2 || !stsDetail.Containers[0].Init || stsDetail.Containers[1].Init {
		t.Fatalf("expected init + regular container specs, got %+v", stsDetail.Containers)
	}

	dsList, err := ListWorkloads(context.Background(), client, WorkloadKindDaemonSets, "prod")
	if err != nil {
		t.Fatalf("ListWorkloads DaemonSets failed: %v", err)
	}
	for _, w := range dsList {
		statusByName[w.Name] = w.Status
	}
	if statusByName["unsynced-ds"] != "Updating" {
		t.Fatalf("expected Updating before ObservedGeneration catches up, got %q", statusByName["unsynced-ds"])
	}
	if statusByName["unmatched-ds"] != "Stopped" {
		t.Fatalf("expected Stopped when DesiredNumberScheduled == 0 after sync, got %q", statusByName["unmatched-ds"])
	}

	pods, err := ListPods(context.Background(), client, "prod", "")
	if err != nil || len(pods) != 1 || pods[0].Status != "Running" {
		t.Fatalf("expected Running for pod with active native sidecar initContainer, got %+v err=%v", pods, err)
	}

	svcDetail, err := GetService(context.Background(), client, "prod", "es-only-svc")
	if err != nil {
		t.Fatalf("GetService EndpointSlice fallback failed: %v", err)
	}
	if svcDetail.Type != "ClusterIP" || len(svcDetail.Endpoints) != 1 || svcDetail.Endpoints[0].PodName != "mesh-pod" {
		t.Fatalf("unexpected service detail from EndpointSlice fallback: %+v", svcDetail)
	}
}

func TestJobAndCronJobOperations(t *testing.T) {
	t.Parallel()

	completions := int32(2)
	suspendFalse := false
	jobCompleted := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "db-migrate", Namespace: "prod"},
		Spec: batchv1.JobSpec{
			Completions: &completions,
			Template:    corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "mig", Image: "migrate:v1"}}}},
		},
		Status: batchv1.JobStatus{
			Succeeded:  2,
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}
	cj := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly-backup", Namespace: "prod", UID: "cj-uid-1"},
		Spec: batchv1.CronJobSpec{
			Schedule:          "0 2 * * *",
			ConcurrencyPolicy: batchv1.ForbidConcurrent,
			Suspend:           &suspendFalse,
			JobTemplate: batchv1.JobTemplateSpec{
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "backup", Image: "restic:0.17"}}}},
				},
			},
		},
	}

	client := fake.NewClientset(jobCompleted, cj)
	var seenGenerateName string
	client.PrependReactor("create", "jobs", func(action k8stesting.Action) (bool, runtime.Object, error) {
		job := action.(k8stesting.CreateAction).GetObject().(*batchv1.Job).DeepCopy()
		if job.Name == "" && job.GenerateName != "" {
			seenGenerateName = job.GenerateName
			job.Name = job.GenerateName + "abc12"
			if err := client.Tracker().Add(job); err != nil {
				return true, nil, err
			}
			return true, job, nil
		}
		return false, nil, nil
	})

	jobs, err := ListWorkloads(context.Background(), client, WorkloadKindJobs, AllNamespaces)
	if err != nil || len(jobs) != 1 || jobs[0].Status != "Completed" || jobs[0].DesiredReplicas != 2 {
		t.Fatalf("unexpected jobs summary: %+v err=%v", jobs, err)
	}

	cronJobs, err := ListWorkloads(context.Background(), client, WorkloadKindCronJobs, AllNamespaces)
	if err != nil || len(cronJobs) != 1 || cronJobs[0].Status != "Running" || cronJobs[0].Schedule != "0 2 * * *" {
		t.Fatalf("unexpected cronjobs summary: %+v err=%v", cronJobs, err)
	}

	if _, err := ScaleWorkload(context.Background(), client, WorkloadKindJobs, "prod", "db-migrate", 1); !errors.Is(err, ErrScaleUnsupported) {
		t.Fatalf("expected ErrScaleUnsupported for Job, got %v", err)
	}
	if _, err := RestartWorkload(context.Background(), client, WorkloadKindCronJobs, "prod", "nightly-backup"); !errors.Is(err, ErrRestartUnsupported) {
		t.Fatalf("expected ErrRestartUnsupported for CronJob, got %v", err)
	}

	triggered, err := TriggerCronJob(context.Background(), client, "prod", "nightly-backup")
	if err != nil || seenGenerateName != "nightly-backup-manual-" || !strings.HasPrefix(triggered.Name, "nightly-backup-manual-") {
		t.Fatalf("expected manual Job triggered via GenerateName, got generateName=%q triggered=%+v err=%v", seenGenerateName, triggered, err)
	}

	suspended, err := SetWorkloadSuspended(context.Background(), client, WorkloadKindCronJobs, "prod", "nightly-backup", true)
	if err != nil || suspended.Status != "Paused" || !suspended.Paused {
		t.Fatalf("expected CronJob suspended status Paused, got %+v err=%v", suspended, err)
	}
}

func TestSecretStringDataRedactionAndServiceClusterIPPreservation(t *testing.T) {
	t.Parallel()

	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "string-only", Namespace: "prod"},
		Type:       corev1.SecretTypeOpaque,
		StringData: map[string]string{"token": "plain-string-secret"},
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "prod", ResourceVersion: "42"},
		Spec: corev1.ServiceSpec{
			Type:       corev1.ServiceTypeClusterIP,
			ClusterIP:  "10.96.10.20",
			ClusterIPs: []string{"10.96.10.20"},
			Ports:      []corev1.ServicePort{{Port: 80}},
		},
	}
	client := fake.NewClientset(sec, svc)

	masked, err := GetSecretMasked(context.Background(), client, "prod", "string-only")
	if err != nil {
		t.Fatalf("GetSecretMasked failed: %v", err)
	}
	if strings.Contains(masked.YAML, "plain-string-secret") || !strings.Contains(masked.YAML, secretRedactedValue) {
		t.Fatalf("expected StringData to be redacted in YAML, got:\n%s", masked.YAML)
	}

	rawSvcYAML := `apiVersion: v1
kind: Service
metadata:
  name: api
  namespace: prod
  resourceVersion: "42"
spec:
  type: ClusterIP
  ports:
    - port: 8080
`
	updatedSvc, err := ApplyServiceYAML(context.Background(), client, "prod", "api", rawSvcYAML)
	if err != nil {
		t.Fatalf("ApplyServiceYAML failed: %v", err)
	}
	if updatedSvc.ClusterIP != "10.96.10.20" {
		t.Fatalf("expected ClusterIP preserved when ResourceVersion is set, got %q", updatedSvc.ClusterIP)
	}
	gotSvc, err := client.CoreV1().Services("prod").Get(context.Background(), "api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get updated service failed: %v", err)
	}
	if len(gotSvc.Spec.ClusterIPs) != 1 || gotSvc.Spec.ClusterIPs[0] != "10.96.10.20" {
		t.Fatalf("expected ClusterIPs preserved, got %v", gotSvc.Spec.ClusterIPs)
	}
}
