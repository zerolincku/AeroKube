package kubeclient

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestWorkloadExtendedDetailFields(t *testing.T) {
	replicas := int32(2)
	partition := int32(1)
	parallelism := int32(3)
	backoff := int32(4)
	deadline := int64(600)
	ttl := int32(120)
	succLimit := int32(5)
	failLimit := int32(2)
	tz := "Asia/Shanghai"
	always := corev1.ContainerRestartPolicyAlways
	priv := true
	runAsUser := int64(1000)
	maxSurge := intstr.FromString("25%")
	maxUnavail := intstr.FromInt32(0)
	scName := "fast-ssd"
	tolSec := int64(30)

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "prod"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{
					MaxSurge:       &maxSurge,
					MaxUnavailable: &maxUnavail,
				},
			},
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					ServiceAccountName: "api-sa",
					NodeSelector:       map[string]string{"disktype": "ssd"},
					Tolerations: []corev1.Toleration{
						{Key: "dedicated", Operator: corev1.TolerationOpEqual, Value: "api", Effect: corev1.TaintEffectNoSchedule, TolerationSeconds: &tolSec},
					},
					Affinity: &corev1.Affinity{
						NodeAffinity: &corev1.NodeAffinity{
							RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
								NodeSelectorTerms: []corev1.NodeSelectorTerm{{}},
							},
						},
					},
					Volumes: []corev1.Volume{
						{Name: "cfg", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: "api-cfg"}}}},
						{Name: "proj", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{Sources: []corev1.VolumeProjection{{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "tls-sec"}}}}}}},
					},
					InitContainers: []corev1.Container{
						{
							Name:          "envoy-sidecar",
							Image:         "envoy:v1",
							RestartPolicy: &always,
						},
						{
							Name:    "db-migrate",
							Image:   "migrate:v1",
							Command: []string{"/bin/sh", "-c"},
							Args:    []string{"migrate up"},
						},
					},
					Containers: []corev1.Container{
						{
							Name:            "server",
							Image:           "api:v2",
							ImagePullPolicy: corev1.PullIfNotPresent,
							Command:         []string{"/app"},
							Args:            []string{"--port=8080"},
							Env: []corev1.EnvVar{
								{Name: "ENV", Value: "prod"},
								{Name: "DB_PASS", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db-sec"}, Key: "pass"}}},
							},
							EnvFrom: []corev1.EnvFromSource{
								{Prefix: "APP_", ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-env"}}},
							},
							LivenessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt32(8080)}},
								PeriodSeconds: 10,
							},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(8080)}},
							},
							StartupProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"cat", "/tmp/ready"}}},
							},
							VolumeMounts: []corev1.VolumeMount{
								{Name: "cfg", MountPath: "/etc/api", ReadOnly: true},
							},
							SecurityContext: &corev1.SecurityContext{
								Privileged: &priv,
								RunAsUser:  &runAsUser,
								Capabilities: &corev1.Capabilities{
									Add:  []corev1.Capability{"NET_ADMIN"},
									Drop: []corev1.Capability{"ALL"},
								},
							},
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:              resource.MustParse("250m"),
									corev1.ResourceMemory:           resource.MustParse("256Mi"),
									corev1.ResourceEphemeralStorage: resource.MustParse("1Gi"),
								},
								Limits: corev1.ResourceList{
									corev1.ResourceCPU:              resource.MustParse("1"),
									corev1.ResourceMemory:           resource.MustParse("1Gi"),
									corev1.ResourceEphemeralStorage: resource.MustParse("2Gi"),
									"nvidia.com/gpu":                resource.MustParse("1"),
								},
							},
						},
					},
				},
			},
		},
	}

	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "prod"},
		Spec: appsv1.StatefulSetSpec{
			Replicas:            &replicas,
			PodManagementPolicy: appsv1.ParallelPodManagement,
			UpdateStrategy: appsv1.StatefulSetUpdateStrategy{
				Type:          appsv1.RollingUpdateStatefulSetStrategyType,
				RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{Partition: &partition},
			},
			VolumeClaimTemplates: []corev1.PersistentVolumeClaim{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "data"},
					Spec: corev1.PersistentVolumeClaimSpec{
						StorageClassName: &scName,
						AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
						Resources:        corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")}},
					},
				},
			},
		},
	}
	pvc0 := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data-db-0", Namespace: "prod"}}
	pvc1 := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data-db-1", Namespace: "prod"}}

	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "prod"},
		Status:     appsv1.DaemonSetStatus{NumberMisscheduled: 1, NumberUnavailable: 2},
	}

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "nightly-1",
			Namespace:       "prod",
			OwnerReferences: []metav1.OwnerReference{{Kind: "CronJob", Name: "nightly"}},
		},
		Spec: batchv1.JobSpec{
			Parallelism:             &parallelism,
			BackoffLimit:            &backoff,
			ActiveDeadlineSeconds:   &deadline,
			TTLSecondsAfterFinished: &ttl,
		},
	}

	cj := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "prod"},
		Spec: batchv1.CronJobSpec{
			Schedule:                   "30 2 * * *",
			TimeZone:                   &tz,
			SuccessfulJobsHistoryLimit: &succLimit,
			FailedJobsHistoryLimit:     &failLimit,
		},
	}

	client := fake.NewClientset(deploy, sts, pvc0, pvc1, ds, job, cj)
	ctx := context.Background()

	dDetail, err := GetWorkload(ctx, client, WorkloadKindDeployments, "prod", "api")
	if err != nil {
		t.Fatalf("GetWorkload Deployment failed: %v", err)
	}
	if dDetail.MaxSurge != "25%" || dDetail.MaxUnavailable != "0" || dDetail.ServiceAccountName != "api-sa" {
		t.Fatalf("unexpected deployment detail fields: %+v", dDetail)
	}
	if len(dDetail.Volumes) != 2 || dDetail.Volumes[1].Type != "Projected" || len(dDetail.AffinitySummary) == 0 || len(dDetail.Tolerations) != 1 {
		t.Fatalf("unexpected pod scheduling/volume fields: volumes=%+v aff=%v tol=%+v", dDetail.Volumes, dDetail.AffinitySummary, dDetail.Tolerations)
	}
	if len(dDetail.Containers) != 3 || !dDetail.Containers[0].Sidecar || dDetail.Containers[1].Sidecar {
		t.Fatalf("expected sidecar flag only on RestartPolicy=Always init container, got %+v", dDetail.Containers)
	}
	mainC := dDetail.Containers[2]
	if mainC.ImagePullPolicy != "IfNotPresent" || mainC.GPULimit != "1" || mainC.EphemeralStorageLimit != "2Gi" {
		t.Fatalf("unexpected container resource/policy fields: %+v", mainC)
	}
	if mainC.LivenessProbe == nil || mainC.ReadinessProbe == nil || mainC.StartupProbe == nil || mainC.SecurityContext == nil || len(mainC.Env) != 2 || len(mainC.EnvFrom) != 1 {
		t.Fatalf("missing probes/security/env on container: %+v", mainC)
	}

	sDetail, err := GetWorkload(ctx, client, WorkloadKindStatefulSets, "prod", "db")
	if err != nil {
		t.Fatalf("GetWorkload StatefulSet failed: %v", err)
	}
	if sDetail.PodManagementPolicy != "Parallel" || sDetail.Partition == nil || *sDetail.Partition != 1 {
		t.Fatalf("unexpected STS detail: %+v", sDetail)
	}
	if len(sDetail.VolumeClaimTemplates) != 1 || len(sDetail.VolumeClaimTemplates[0].BoundPVCs) != 2 || sDetail.VolumeClaimTemplates[0].BoundPVCs[0] != "data-db-0" {
		t.Fatalf("expected bound PVCs on STS volumeClaimTemplates, got %+v", sDetail.VolumeClaimTemplates)
	}

	dsDetail, err := GetWorkload(ctx, client, WorkloadKindDaemonSets, "prod", "agent")
	if err != nil || dsDetail.NumberMisscheduled != 1 || dsDetail.NumberUnavailable != 2 {
		t.Fatalf("unexpected DS detail: %+v err=%v", dsDetail, err)
	}

	jDetail, err := GetWorkload(ctx, client, WorkloadKindJobs, "prod", "nightly-1")
	if err != nil || jDetail.OwnerCronJob != "nightly" || jDetail.Parallelism == nil || *jDetail.Parallelism != 3 || *jDetail.BackoffLimit != 4 {
		t.Fatalf("unexpected Job detail: %+v err=%v", jDetail, err)
	}

	cjDetail, err := GetWorkload(ctx, client, WorkloadKindCronJobs, "prod", "nightly")
	if err != nil || cjDetail.TimeZone != "Asia/Shanghai" || cjDetail.NextScheduleTime == nil || *cjDetail.SuccessfulJobsHistoryLimit != 5 || *cjDetail.FailedJobsHistoryLimit != 2 {
		t.Fatalf("unexpected CronJob detail: %+v err=%v", cjDetail, err)
	}
}

func TestCronScheduleParser(t *testing.T) {
	base := time.Date(2026, 6, 15, 10, 20, 0, 0, time.UTC)

	if next := nextCronTime("@hourly", "", false, base); next == nil || !next.Equal(time.Date(2026, 6, 15, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected @hourly -> 11:00 UTC, got %v", next)
	}
	if next := nextCronTime("@daily", "Asia/Shanghai", false, base); next == nil || !next.Equal(time.Date(2026, 6, 15, 16, 0, 0, 0, time.UTC)) {
		// Asia/Shanghai is UTC+8, midnight in Shanghai is 16:00 UTC
		t.Fatalf("expected @daily Asia/Shanghai -> 16:00 UTC, got %v", next)
	}
	if next := nextCronTime("*/15 * * * *", "", true, base); next != nil {
		t.Fatalf("expected nil NextScheduleTime when suspended, got %v", next)
	}
	if next := nextCronTime("invalid cron", "", false, base); next != nil {
		t.Fatalf("expected nil NextScheduleTime on invalid cron, got %v", next)
	}
	if next := nextCronTime("0 0 * * *", "Invalid/Zone", false, base); next != nil {
		t.Fatalf("expected nil NextScheduleTime on invalid timezone, got %v", next)
	}
	// Step + weekday name
	if next := nextCronTime("0 9 * * MON-FRI", "UTC", false, time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)); next == nil || next.Weekday() != time.Monday {
		// 2026-06-13 is Saturday -> next weekday 09:00 is Monday 2026-06-15
		t.Fatalf("expected Monday, got %v", next)
	}
}

func TestStatefulSetAndDaemonSetRevisionsAndRollback(t *testing.T) {
	stsUID := types.UID("sts-uid-1")
	dsUID := types.UID("ds-uid-1")
	isCtrl := true

	makeCRData := func(image string) runtime.RawExtension {
		raw, _ := json.Marshal(map[string]any{
			"spec": map[string]any{
				"template": corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "demo"}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: image}}},
				},
			},
		})
		return runtime.RawExtension{Raw: raw}
	}

	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "default", UID: stsUID},
		Spec: appsv1.StatefulSetSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "demo"}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "db:v2"}}},
			},
		},
		Status: appsv1.StatefulSetStatus{CurrentRevision: "db-rev2", UpdateRevision: "db-rev2"},
	}
	stsCR1 := &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{Name: "db-rev1", Namespace: "default", Annotations: map[string]string{changeCauseAnnotation: "init"}, OwnerReferences: []metav1.OwnerReference{{Kind: "StatefulSet", Name: "db", UID: stsUID, Controller: &isCtrl}}},
		Revision:   1,
		Data:       makeCRData("db:v1"),
	}
	stsCR2 := &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{Name: "db-rev2", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "StatefulSet", Name: "db", UID: stsUID, Controller: &isCtrl}}},
		Revision:   2,
		Data:       makeCRData("db:v2"),
	}

	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "default", UID: dsUID, Annotations: map[string]string{"deprecated.daemonset.template.generation": "2"}},
		Spec: appsv1.DaemonSetSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "demo"}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "agent:v2"}}},
			},
		},
	}
	dsCR1 := &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-rev1", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "agent", UID: dsUID, Controller: &isCtrl}}},
		Revision:   1,
		Data:       makeCRData("agent:v1"),
	}
	dsCR2 := &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-rev2", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "agent", UID: dsUID, Controller: &isCtrl}}},
		Revision:   2,
		Data:       makeCRData("agent:v2"),
	}

	client := fake.NewClientset(sts, stsCR1, stsCR2, ds, dsCR1, dsCR2)
	ctx := context.Background()

	stsRevs, err := ListWorkloadRevisions(ctx, client, WorkloadKindStatefulSets, "default", "db")
	if err != nil || len(stsRevs) != 2 || !stsRevs[0].Current || stsRevs[0].ControllerRevision != "db-rev2" || stsRevs[1].PodTemplateYAML == "" {
		t.Fatalf("unexpected STS revisions: %+v err=%v", stsRevs, err)
	}
	if _, err := RollbackWorkload(ctx, client, WorkloadKindStatefulSets, "default", "db", 2); !errors.Is(err, ErrRollbackSameRevision) {
		t.Fatalf("expected ErrRollbackSameRevision, got %v", err)
	}
	rolledSTS, err := RollbackWorkload(ctx, client, WorkloadKindStatefulSets, "default", "db", 0)
	if err != nil || rolledSTS.Images[0] != "db:v1" {
		t.Fatalf("expected STS rollback to db:v1, got %+v err=%v", rolledSTS, err)
	}

	dsRevs, err := ListWorkloadRevisions(ctx, client, WorkloadKindDaemonSets, "default", "agent")
	if err != nil || len(dsRevs) != 2 || !dsRevs[0].Current {
		t.Fatalf("unexpected DS revisions: %+v err=%v", dsRevs, err)
	}
	rolledDS, err := RollbackWorkload(ctx, client, WorkloadKindDaemonSets, "default", "agent", 1)
	if err != nil || rolledDS.Images[0] != "agent:v1" {
		t.Fatalf("expected DS rollback to agent:v1, got %+v err=%v", rolledDS, err)
	}

	if _, err := ListWorkloadRevisions(ctx, client, WorkloadKindJobs, "default", "j1"); !errors.Is(err, ErrRevisionUnsupported) {
		t.Fatalf("expected ErrRevisionUnsupported for Jobs, got %v", err)
	}
}

func TestWorkloadPodsEventsJobsRerunCleanupQuickUpdateAndDryRun(t *testing.T) {
	depUID := types.UID("dep-1")
	rsUID := types.UID("rs-1")
	cjUID := types.UID("cj-1")
	jobUID := types.UID("job-1")
	isCtrl := true
	replicas := int32(1)

	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: depUID},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "nginx",
						Image: "nginx:1.25",
						Env: []corev1.EnvVar{
							{Name: "SECRET_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "sec"}, Key: "k"}}},
							{Name: "PLAIN", Value: "old"},
						},
					}},
				},
			},
		},
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "web-rs1", Namespace: "default", UID: rsUID, Labels: map[string]string{"app": "web"}, OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "web", UID: depUID, Controller: &isCtrl}}},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-rs1-pod1", Namespace: "default", Labels: map[string]string{"app": "web"}, OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-rs1", UID: rsUID, Controller: &isCtrl}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	unrelatedPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "other-pod", Namespace: "default", Labels: map[string]string{"app": "web"}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	evPod := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "ev-pod", Namespace: "default"}, InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-rs1-pod1"}, Reason: "Started"}
	evOther := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "ev-other", Namespace: "default"}, InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "other-pod"}, Reason: "Noise"}

	cj := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: "cron", Namespace: "default", UID: cjUID}}
	doneJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "cron-done", Namespace: "default", UID: jobUID, Labels: map[string]string{"controller-uid": "abc"}, OwnerReferences: []metav1.OwnerReference{{Kind: "CronJob", Name: "cron", UID: cjUID, Controller: &isCtrl}}},
		Spec:       batchv1.JobSpec{Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"batch.kubernetes.io/job-name": "cron-done"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "job", Image: "busybox"}}}}},
		Status:     batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}},
	}
	failJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "cron-fail", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "CronJob", Name: "cron", UID: cjUID, Controller: &isCtrl}}},
		Status:     batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}},
	}
	activeJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "cron-active", Namespace: "default"},
		Status:     batchv1.JobStatus{Active: 1},
	}
	cjPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "cron-done-pod", Namespace: "default", OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "cron-done", UID: jobUID, Controller: &isCtrl}}},
	}

	client := fake.NewClientset(dep, rs, pod, unrelatedPod, evPod, evOther, cj, doneJob, failJob, activeJob, cjPod)
	ctx := context.Background()

	// ListWorkloadPods excludes unrelatedPod without OwnerReference
	pods, err := ListWorkloadPods(ctx, client, WorkloadKindDeployments, "default", "web")
	if err != nil || len(pods) != 1 || pods[0].Name != "web-rs1-pod1" {
		t.Fatalf("expected only owned pod, got %+v err=%v", pods, err)
	}
	cjPods, err := ListWorkloadPods(ctx, client, WorkloadKindCronJobs, "default", "cron")
	if err != nil || len(cjPods) != 1 || cjPods[0].Name != "cron-done-pod" {
		t.Fatalf("expected cronjob -> job -> pod chain, got %+v err=%v", cjPods, err)
	}

	events, err := ListWorkloadEvents(ctx, client, WorkloadKindDeployments, "default", "web")
	if err != nil || len(events) != 1 || events[0].Name != "ev-pod" {
		t.Fatalf("expected only owned workload events, got %+v err=%v", events, err)
	}

	cjJobs, err := ListCronJobJobs(ctx, client, "default", "cron")
	if err != nil || len(cjJobs) != 2 {
		t.Fatalf("expected 2 jobs owned by cron, got %+v err=%v", cjJobs, err)
	}

	// RerunJob strips auto labels and generates new job
	rerun, err := RerunJob(ctx, client, "default", "cron-done")
	if err != nil || rerun.Kind != WorkloadKindJobs {
		t.Fatalf("RerunJob failed: %v (res=%+v)", err, rerun)
	}

	// QuickUpdateWorkload updates image, resources, replicas, env (preserving ValueFrom!)
	newRep := int32(4)
	cpuLim := "500m"
	updated, err := QuickUpdateWorkload(ctx, client, WorkloadKindDeployments, "default", "web", QuickUpdateWorkloadParams{
		Replicas: &newRep,
		Containers: []QuickContainerUpdate{{
			Name:     "nginx",
			Image:    "nginx:1.27",
			CPULimit: &cpuLim,
			Env:      &[]QuickEnvVar{{Name: "PLAIN", Value: "new"}, {Name: "EXTRA", Value: "1"}},
		}},
	})
	if err != nil || updated.DesiredReplicas != 4 || updated.Containers[0].Image != "nginx:1.27" || updated.Containers[0].CPULimit != "500m" || len(updated.Containers[0].Env) != 3 {
		t.Fatalf("unexpected QuickUpdateWorkload result: %+v err=%v", updated, err)
	}

	// DryRun ApplyWorkloadYAMLWithOptions returns preview without persisting
	var sawDryRun bool
	client.PrependReactor("update", "deployments", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if ua, ok := action.(k8stesting.UpdateActionImpl); ok && len(ua.UpdateOptions.DryRun) > 0 && ua.UpdateOptions.DryRun[0] == metav1.DryRunAll {
			sawDryRun = true
		}
		return false, nil, nil
	})
	dryYAML := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: default
spec:
  replicas: 9
  selector:
    matchLabels:
      app: web
  template:
    metadata:
      labels:
        app: web
    spec:
      containers:
        - name: nginx
          image: nginx:dry
`
	preview, err := ApplyWorkloadYAMLWithOptions(ctx, client, WorkloadKindDeployments, "default", "web", dryYAML, true)
	if err != nil || !sawDryRun || preview.DesiredReplicas != 9 || preview.Images[0] != "nginx:dry" {
		t.Fatalf("unexpected DryRun result: preview=%+v sawDryRun=%v err=%v", preview, sawDryRun, err)
	}

	// CleanupJobs deletes completed and failed jobs, leaves active job
	res, err := CleanupJobs(ctx, client, "default", []string{"completed", "failed"})
	if err != nil || res.DeletedCount != 2 {
		t.Fatalf("expected 2 cleaned jobs, got %+v err=%v", res, err)
	}
	if _, err := client.BatchV1().Jobs("default").Get(ctx, "cron-active", metav1.GetOptions{}); apierrors.IsNotFound(err) {
		t.Fatalf("active job should not be deleted by CleanupJobs")
	}
}
