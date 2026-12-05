package kubeclient

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// TopologyNode 表示资源关系拓扑图中的单个 Kubernetes 对象节点。
type TopologyNode struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Namespace  string `json:"namespace,omitempty"`
	Status     string `json:"status"` // healthy | warning | error | neutral
	Subtitle   string `json:"subtitle,omitempty"`
	Layer      int    `json:"layer"` // <0=Upstream Owner/CRD, 0=Ingress, 1=Service, 2=Workload, 3=Controller(RS/Job), 4=Pod, 5=Dependencies
	CRDName    string `json:"crd_name,omitempty"`
	CRDVersion string `json:"crd_version,omitempty"`
}

// TopologyEdge 表示拓扑图中两个资源之间的有向依赖关系。
type TopologyEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label,omitempty"`
}

// WorkloadTopology 汇总以指定工作负载为中心的上游流量入口、下属实例与下游配置/存储/节点依赖。
type WorkloadTopology struct {
	RootID string         `json:"root_id"`
	Nodes  []TopologyNode `json:"nodes"`
	Edges  []TopologyEdge `json:"edges"`
}

type topologyGraphBuilder struct {
	nodeMap map[string]TopologyNode
	edgeSet map[string]TopologyEdge
}

func newTopologyGraphBuilder() *topologyGraphBuilder {
	return &topologyGraphBuilder{
		nodeMap: make(map[string]TopologyNode),
		edgeSet: make(map[string]TopologyEdge),
	}
}

func topoNodeID(kind, namespace, name string) string {
	if namespace == "" {
		return fmt.Sprintf("%s/%s", kind, name)
	}
	return fmt.Sprintf("%s/%s/%s", kind, namespace, name)
}

func (b *topologyGraphBuilder) addNode(n TopologyNode) {
	if n.ID == "" {
		n.ID = topoNodeID(n.Kind, n.Namespace, n.Name)
	}
	if _, exists := b.nodeMap[n.ID]; !exists {
		b.nodeMap[n.ID] = n
	}
}

func (b *topologyGraphBuilder) addEdge(source, target, label string) {
	if source == "" || target == "" || source == target {
		return
	}
	key := source + "->" + target + ":" + label
	if _, exists := b.edgeSet[key]; !exists {
		b.edgeSet[key] = TopologyEdge{Source: source, Target: target, Label: label}
	}
}

func (b *topologyGraphBuilder) build(rootID string) WorkloadTopology {
	nodes := make([]TopologyNode, 0, len(b.nodeMap))
	for _, n := range b.nodeMap {
		nodes = append(nodes, n)
	}
	slices.SortFunc(nodes, func(a, c TopologyNode) int {
		if v := cmp.Compare(a.Layer, c.Layer); v != 0 {
			return v
		}
		if v := cmp.Compare(a.Kind, c.Kind); v != 0 {
			return v
		}
		return cmp.Compare(a.Name, c.Name)
	})

	edges := make([]TopologyEdge, 0, len(b.edgeSet))
	for _, e := range b.edgeSet {
		edges = append(edges, e)
	}
	slices.SortFunc(edges, func(a, c TopologyEdge) int {
		if v := cmp.Compare(a.Source, c.Source); v != 0 {
			return v
		}
		if v := cmp.Compare(a.Target, c.Target); v != 0 {
			return v
		}
		return cmp.Compare(a.Label, c.Label)
	})

	return WorkloadTopology{
		RootID: rootID,
		Nodes:  nodes,
		Edges:  edges,
	}
}

// GetWorkloadTopology 构建以指定工作负载为中心的多层资源关系拓扑图。
func GetWorkloadTopology(
	ctx context.Context,
	client kubernetes.Interface,
	namespace string,
	kind WorkloadKind,
	name string,
	dynClients ...dynamic.Interface,
) (WorkloadTopology, error) {
	return GetWorkloadTopologyWithCache(ctx, client, nil, namespace, kind, name, dynClients...)
}

// GetWorkloadTopologyWithCache 优先通过 Per-Cluster Informer 缓存构建工作负载关系拓扑，未就绪资源自动回落 APIServer。
func GetWorkloadTopologyWithCache(
	ctx context.Context,
	client kubernetes.Interface,
	clusterCache *ClusterCache,
	namespace string,
	kind WorkloadKind,
	name string,
	dynClients ...dynamic.Interface,
) (WorkloadTopology, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadTopology{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return WorkloadTopology{}, fmt.Errorf("workload name is required")
	}

	var dynClient dynamic.Interface
	if len(dynClients) > 0 {
		dynClient = dynClients[0]
	}

	reader := newTopoReader(client, clusterCache)
	if clusterCache != nil {
		prewarmResources := []CacheResource{CacheResourcePods, CacheResourceServices, CacheResourceIngresses}
		switch kind {
		case WorkloadKindDeployments:
			prewarmResources = append(prewarmResources, CacheResourceDeployments, CacheResourceReplicaSets)
		case WorkloadKindStatefulSets:
			prewarmResources = append(prewarmResources, CacheResourceStatefulSets)
		case WorkloadKindDaemonSets:
			prewarmResources = append(prewarmResources, CacheResourceDaemonSets)
		case WorkloadKindJobs:
			prewarmResources = append(prewarmResources, CacheResourceJobs)
		case WorkloadKindCronJobs:
			prewarmResources = append(prewarmResources, CacheResourceCronJobs, CacheResourceJobs)
		}
		reader.prewarm(ctx, prewarmResources...)
	}

	g := newTopologyGraphBuilder()
	var (
		rootID         string
		rootUID        types.UID
		rootOwners     []metav1.OwnerReference
		podTemplate    *corev1.PodTemplateSpec
		controllerUIDs = make(map[types.UID]string) // UID -> nodeID
	)

	switch kind {
	case WorkloadKindDeployments:
		dep, err := reader.getDeployment(ctx, namespace, name)
		if err != nil {
			return WorkloadTopology{}, err
		}
		desired := int32(1)
		if dep.Spec.Replicas != nil {
			desired = *dep.Spec.Replicas
		}
		status := "healthy"
		if desired == 0 {
			status = "neutral"
		} else if dep.Status.ReadyReplicas < desired {
			status = "warning"
		}
		rootID = topoNodeID("Deployment", namespace, dep.Name)
		rootUID = dep.UID
		rootOwners = dep.OwnerReferences
		podTemplate = &dep.Spec.Template
		g.addNode(TopologyNode{
			ID:        rootID,
			Kind:      "Deployment",
			Name:      dep.Name,
			Namespace: namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("%d/%d Ready", dep.Status.ReadyReplicas, desired),
			Layer:     2,
		})

		if rsList, rsErr := reader.listReplicaSets(ctx, namespace, false); rsErr == nil {
			for _, rs := range rsList {
				if !isOwnedBy(rs.OwnerReferences, rootUID) {
					continue
				}
				rsDesired := int32(0)
				if rs.Spec.Replicas != nil {
					rsDesired = *rs.Spec.Replicas
				}
				// 仅展示活跃 ReplicaSet，避免几十个历史 0 副本 RS 撑爆拓扑图
				if rsDesired == 0 && rs.Status.Replicas == 0 {
					continue
				}
				rsID := topoNodeID("ReplicaSet", namespace, rs.Name)
				rsStatus := "healthy"
				if rs.Status.ReadyReplicas < rsDesired {
					rsStatus = "warning"
				}
				g.addNode(TopologyNode{
					ID:        rsID,
					Kind:      "ReplicaSet",
					Name:      rs.Name,
					Namespace: namespace,
					Status:    rsStatus,
					Subtitle:  fmt.Sprintf("%d/%d Ready", rs.Status.ReadyReplicas, rsDesired),
					Layer:     3,
				})
				g.addEdge(rootID, rsID, "manages")
				controllerUIDs[rs.UID] = rsID
			}
		}

	case WorkloadKindStatefulSets:
		sts, err := reader.getStatefulSet(ctx, namespace, name)
		if err != nil {
			return WorkloadTopology{}, err
		}
		desired := int32(1)
		if sts.Spec.Replicas != nil {
			desired = *sts.Spec.Replicas
		}
		status := "healthy"
		if desired == 0 {
			status = "neutral"
		} else if sts.Status.ReadyReplicas < desired {
			status = "warning"
		}
		rootID = topoNodeID("StatefulSet", namespace, sts.Name)
		rootUID = sts.UID
		rootOwners = sts.OwnerReferences
		podTemplate = &sts.Spec.Template
		g.addNode(TopologyNode{
			ID:        rootID,
			Kind:      "StatefulSet",
			Name:      sts.Name,
			Namespace: namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("%d/%d Ready", sts.Status.ReadyReplicas, desired),
			Layer:     2,
		})
		controllerUIDs[rootUID] = rootID

	case WorkloadKindDaemonSets:
		ds, err := reader.getDaemonSet(ctx, namespace, name)
		if err != nil {
			return WorkloadTopology{}, err
		}
		status := "healthy"
		if ds.Status.NumberReady < ds.Status.DesiredNumberScheduled {
			status = "warning"
		}
		rootID = topoNodeID("DaemonSet", namespace, ds.Name)
		rootUID = ds.UID
		rootOwners = ds.OwnerReferences
		podTemplate = &ds.Spec.Template
		g.addNode(TopologyNode{
			ID:        rootID,
			Kind:      "DaemonSet",
			Name:      ds.Name,
			Namespace: namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("%d/%d Ready", ds.Status.NumberReady, ds.Status.DesiredNumberScheduled),
			Layer:     2,
		})
		controllerUIDs[rootUID] = rootID

	case WorkloadKindJobs:
		job, err := reader.getJob(ctx, namespace, name)
		if err != nil {
			return WorkloadTopology{}, err
		}
		status := "healthy"
		if job.Status.Failed > 0 && job.Status.Succeeded == 0 {
			status = "error"
		} else if job.Status.Active > 0 {
			status = "warning"
		}
		rootID = topoNodeID("Job", namespace, job.Name)
		rootUID = job.UID
		rootOwners = job.OwnerReferences
		podTemplate = &job.Spec.Template
		g.addNode(TopologyNode{
			ID:        rootID,
			Kind:      "Job",
			Name:      job.Name,
			Namespace: namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("Succeeded %d / Active %d", job.Status.Succeeded, job.Status.Active),
			Layer:     2,
		})
		controllerUIDs[rootUID] = rootID

	case WorkloadKindCronJobs:
		cj, err := reader.getCronJob(ctx, namespace, name)
		if err != nil {
			return WorkloadTopology{}, err
		}
		status := "healthy"
		if cj.Spec.Suspend != nil && *cj.Spec.Suspend {
			status = "neutral"
		}
		rootID = topoNodeID("CronJob", namespace, cj.Name)
		rootUID = cj.UID
		rootOwners = cj.OwnerReferences
		podTemplate = &cj.Spec.JobTemplate.Spec.Template
		g.addNode(TopologyNode{
			ID:        rootID,
			Kind:      "CronJob",
			Name:      cj.Name,
			Namespace: namespace,
			Status:    status,
			Subtitle:  cj.Spec.Schedule,
			Layer:     2,
		})
		if jobList, jErr := reader.listJobs(ctx, namespace, false); jErr == nil {
			ownedJobs := make([]int, 0)
			for i, job := range jobList {
				if isOwnedBy(job.OwnerReferences, rootUID) {
					ownedJobs = append(ownedJobs, i)
				}
			}
			slices.SortFunc(ownedJobs, func(i, j int) int {
				return jobList[j].CreationTimestamp.Compare(jobList[i].CreationTimestamp.Time)
			})
			if len(ownedJobs) > 5 {
				ownedJobs = ownedJobs[:5]
			}
			for _, idx := range ownedJobs {
				job := jobList[idx]
				jID := topoNodeID("Job", namespace, job.Name)
				jStatus := "healthy"
				if job.Status.Failed > 0 && job.Status.Succeeded == 0 {
					jStatus = "error"
				} else if job.Status.Active > 0 {
					jStatus = "warning"
				}
				g.addNode(TopologyNode{
					ID:        jID,
					Kind:      "Job",
					Name:      job.Name,
					Namespace: namespace,
					Status:    jStatus,
					Subtitle:  fmt.Sprintf("Succeeded %d", job.Status.Succeeded),
					Layer:     3,
				})
				g.addEdge(rootID, jID, "manages")
				controllerUIDs[job.UID] = jID
			}
		}
	default:
		return WorkloadTopology{}, fmt.Errorf("unsupported workload kind: %s", kind)
	}

	// 收集下属 Pods（Layer 4）以及 Pod 调度到的 Node（Layer 5）
	matchedPods := make([]*corev1.Pod, 0)
	if podList, pErr := reader.listPods(ctx, namespace, false); pErr == nil {
		for _, pod := range podList {
			ownerNodeID := ""
			for _, ref := range pod.OwnerReferences {
				if id, ok := controllerUIDs[ref.UID]; ok {
					ownerNodeID = id
					break
				}
			}
			if ownerNodeID == "" {
				continue
			}
			matchedPods = append(matchedPods, pod)
			if len(matchedPods) > 20 {
				continue
			}
			pID := topoNodeID("Pod", namespace, pod.Name)
			dispStatus := computePodDisplayStatus(pod)
			var pStatus string
			switch strings.ToLower(dispStatus) {
			case "running", "succeeded":
				pStatus = "healthy"
			case "pending", "containercreating", "terminating", "init":
				pStatus = "warning"
			default:
				pStatus = "error"
			}
			subtitle := dispStatus
			if pod.Status.PodIP != "" {
				subtitle = fmt.Sprintf("%s · %s", dispStatus, pod.Status.PodIP)
			}
			g.addNode(TopologyNode{
				ID:        pID,
				Kind:      "Pod",
				Name:      pod.Name,
				Namespace: namespace,
				Status:    pStatus,
				Subtitle:  subtitle,
				Layer:     4,
			})
			g.addEdge(ownerNodeID, pID, "manages")

			if pod.Spec.NodeName != "" {
				nID := topoNodeID("Node", "", pod.Spec.NodeName)
				g.addNode(TopologyNode{
					ID:       nID,
					Kind:     "Node",
					Name:     pod.Spec.NodeName,
					Status:   "neutral",
					Subtitle: pod.Status.HostIP,
					Layer:    5,
				})
				g.addEdge(pID, nID, "scheduled")
			}
		}
	}

	// 收集上游 Service（Layer 1）与 Ingress（Layer 0）
	matchedServices := make(map[string]string) // serviceName -> nodeID
	if svcList, sErr := reader.listServices(ctx, namespace, false); sErr == nil {
		for _, svc := range svcList {
			if len(svc.Spec.Selector) == 0 {
				continue
			}
			sel := labels.SelectorFromSet(svc.Spec.Selector)
			matched := false
			if podTemplate != nil && len(podTemplate.Labels) > 0 && sel.Matches(labels.Set(podTemplate.Labels)) {
				matched = true
			}
			if !matched {
				for _, pod := range matchedPods {
					if sel.Matches(labels.Set(pod.Labels)) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
			sID := topoNodeID("Service", namespace, svc.Name)
			subtitle := string(svc.Spec.Type)
			if svc.Spec.ClusterIP != "" && svc.Spec.ClusterIP != "None" {
				subtitle = fmt.Sprintf("%s · %s", svc.Spec.Type, svc.Spec.ClusterIP)
			}
			g.addNode(TopologyNode{
				ID:        sID,
				Kind:      "Service",
				Name:      svc.Name,
				Namespace: namespace,
				Status:    "healthy",
				Subtitle:  subtitle,
				Layer:     1,
			})
			g.addEdge(sID, rootID, "selects")
			matchedServices[svc.Name] = sID
		}
	}

	if len(matchedServices) > 0 {
		if ingList, iErr := reader.listIngresses(ctx, namespace, false); iErr == nil {
			for _, ing := range ingList {
				linkedSvcs := make(map[string]struct{})
				if ing.Spec.DefaultBackend != nil && ing.Spec.DefaultBackend.Service != nil {
					if _, ok := matchedServices[ing.Spec.DefaultBackend.Service.Name]; ok {
						linkedSvcs[ing.Spec.DefaultBackend.Service.Name] = struct{}{}
					}
				}
				hosts := make([]string, 0, len(ing.Spec.Rules))
				for _, rule := range ing.Spec.Rules {
					if rule.Host != "" {
						hosts = append(hosts, rule.Host)
					}
					if rule.HTTP == nil {
						continue
					}
					for _, path := range rule.HTTP.Paths {
						if path.Backend.Service != nil {
							if _, ok := matchedServices[path.Backend.Service.Name]; ok {
								linkedSvcs[path.Backend.Service.Name] = struct{}{}
							}
						}
					}
				}
				if len(linkedSvcs) == 0 {
					continue
				}
				ingID := topoNodeID("Ingress", namespace, ing.Name)
				g.addNode(TopologyNode{
					ID:        ingID,
					Kind:      "Ingress",
					Name:      ing.Name,
					Namespace: namespace,
					Status:    "healthy",
					Subtitle:  strings.Join(hosts, ", "),
					Layer:     0,
				})
				for svcName := range linkedSvcs {
					g.addEdge(ingID, matchedServices[svcName], "routes")
				}
			}
		}
	}

	// 追溯上游 CRD / OwnerReferences（Layer -1, -2, ...）
	if len(rootOwners) > 0 {
		attachUpstreamOwners(ctx, client, dynClient, g, namespace, rootID, rootOwners, -1, 4, map[string]bool{rootID: true})
	}

	// 收集下游配置与存储依赖（ConfigMap / Secret / PVC，Layer 5）
	if podTemplate != nil {
		attachPodSpecDependencies(g, rootID, namespace, &podTemplate.Spec)
	}

	return g.build(rootID), nil
}

// GetPodTopology 构建以指定 Pod 为中心的多层资源关系拓扑图（上游 CRD/OwnerReferences、Ingress/Service、归属控制器链与下游 Node/ConfigMap/Secret/PVC）。
func GetPodTopology(
	ctx context.Context,
	client kubernetes.Interface,
	namespace string,
	name string,
	dynClients ...dynamic.Interface,
) (WorkloadTopology, error) {
	return GetPodTopologyWithCache(ctx, client, nil, namespace, name, dynClients...)
}

// GetPodTopologyWithCache 优先通过 Per-Cluster Informer 缓存构建 Pod 关系拓扑，未就绪资源自动回落 APIServer。
func GetPodTopologyWithCache(
	ctx context.Context,
	client kubernetes.Interface,
	clusterCache *ClusterCache,
	namespace string,
	name string,
	dynClients ...dynamic.Interface,
) (WorkloadTopology, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadTopology{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return WorkloadTopology{}, fmt.Errorf("pod name is required")
	}

	var dynClient dynamic.Interface
	if len(dynClients) > 0 {
		dynClient = dynClients[0]
	}

	reader := newTopoReader(client, clusterCache)
	if clusterCache != nil {
		reader.prewarm(ctx, CacheResourcePods, CacheResourceServices, CacheResourceIngresses)
	}

	pod, err := reader.getPod(ctx, namespace, name)
	if err != nil {
		return WorkloadTopology{}, err
	}

	g := newTopologyGraphBuilder()
	rootID := topoNodeID("Pod", namespace, pod.Name)
	visitedOwners := map[string]bool{rootID: true}
	dispStatus := computePodDisplayStatus(pod)
	var pStatus string
	switch strings.ToLower(dispStatus) {
	case "running", "succeeded":
		pStatus = "healthy"
	case "pending", "containercreating", "terminating", "init":
		pStatus = "warning"
	default:
		pStatus = "error"
	}
	subtitle := dispStatus
	if pod.Status.PodIP != "" {
		subtitle = fmt.Sprintf("%s · %s", dispStatus, pod.Status.PodIP)
	}
	g.addNode(TopologyNode{
		ID:        rootID,
		Kind:      "Pod",
		Name:      pod.Name,
		Namespace: namespace,
		Status:    pStatus,
		Subtitle:  subtitle,
		Layer:     4,
	})

	// 向上追溯 OwnerReferences（Layer 2 / Layer 3）
	for _, ref := range pod.OwnerReferences {
		switch ref.Kind {
		case "ReplicaSet":
			rsID := topoNodeID("ReplicaSet", namespace, ref.Name)
			rsStatus := "neutral"
			rsSubtitle := ""
			var rsOwners []metav1.OwnerReference
			if rs, rsErr := reader.getReplicaSet(ctx, namespace, ref.Name); rsErr == nil {
				rsDesired := int32(0)
				if rs.Spec.Replicas != nil {
					rsDesired = *rs.Spec.Replicas
				}
				rsStatus = "healthy"
				if rs.Status.ReadyReplicas < rsDesired {
					rsStatus = "warning"
				}
				rsSubtitle = fmt.Sprintf("%d/%d Ready", rs.Status.ReadyReplicas, rsDesired)
				rsOwners = rs.OwnerReferences
			}
			g.addNode(TopologyNode{
				ID:        rsID,
				Kind:      "ReplicaSet",
				Name:      ref.Name,
				Namespace: namespace,
				Status:    rsStatus,
				Subtitle:  rsSubtitle,
				Layer:     3,
			})
			g.addEdge(rsID, rootID, "manages")

			for _, up := range rsOwners {
				if up.Kind == "Deployment" {
					depID := topoNodeID("Deployment", namespace, up.Name)
					depStatus := "neutral"
					depSubtitle := ""
					var depOwners []metav1.OwnerReference
					if dep, depErr := reader.getDeployment(ctx, namespace, up.Name); depErr == nil {
						desired := int32(1)
						if dep.Spec.Replicas != nil {
							desired = *dep.Spec.Replicas
						}
						depStatus = "healthy"
						if desired == 0 {
							depStatus = "neutral"
						} else if dep.Status.ReadyReplicas < desired {
							depStatus = "warning"
						}
						depSubtitle = fmt.Sprintf("%d/%d Ready", dep.Status.ReadyReplicas, desired)
						depOwners = dep.OwnerReferences
					}
					g.addNode(TopologyNode{
						ID:        depID,
						Kind:      "Deployment",
						Name:      up.Name,
						Namespace: namespace,
						Status:    depStatus,
						Subtitle:  depSubtitle,
						Layer:     2,
					})
					g.addEdge(depID, rsID, "manages")
					visitedOwners[depID] = true
					if len(depOwners) > 0 {
						attachUpstreamOwners(ctx, client, dynClient, g, namespace, depID, depOwners, -1, 4, visitedOwners)
					}
				} else {
					attachUpstreamOwners(ctx, client, dynClient, g, namespace, rsID, []metav1.OwnerReference{up}, 2, 4, visitedOwners)
				}
			}

		case "Job":
			jID := topoNodeID("Job", namespace, ref.Name)
			jStatus := "neutral"
			jSubtitle := ""
			var jobOwners []metav1.OwnerReference
			if job, jErr := reader.getJob(ctx, namespace, ref.Name); jErr == nil {
				jStatus = "healthy"
				if job.Status.Failed > 0 && job.Status.Succeeded == 0 {
					jStatus = "error"
				} else if job.Status.Active > 0 {
					jStatus = "warning"
				}
				jSubtitle = fmt.Sprintf("Succeeded %d / Active %d", job.Status.Succeeded, job.Status.Active)
				jobOwners = job.OwnerReferences
			}
			jLayer := 2
			if len(jobOwners) > 0 {
				jLayer = 3
			}
			g.addNode(TopologyNode{
				ID:        jID,
				Kind:      "Job",
				Name:      ref.Name,
				Namespace: namespace,
				Status:    jStatus,
				Subtitle:  jSubtitle,
				Layer:     jLayer,
			})
			g.addEdge(jID, rootID, "manages")

			for _, up := range jobOwners {
				if up.Kind == "CronJob" {
					cjID := topoNodeID("CronJob", namespace, up.Name)
					cjStatus := "neutral"
					cjSubtitle := ""
					var cjOwners []metav1.OwnerReference
					if cj, cjErr := reader.getCronJob(ctx, namespace, up.Name); cjErr == nil {
						cjStatus = "healthy"
						if cj.Spec.Suspend != nil && *cj.Spec.Suspend {
							cjStatus = "neutral"
						}
						cjSubtitle = cj.Spec.Schedule
						cjOwners = cj.OwnerReferences
					}
					g.addNode(TopologyNode{
						ID:        cjID,
						Kind:      "CronJob",
						Name:      up.Name,
						Namespace: namespace,
						Status:    cjStatus,
						Subtitle:  cjSubtitle,
						Layer:     2,
					})
					g.addEdge(cjID, jID, "manages")
					visitedOwners[cjID] = true
					if len(cjOwners) > 0 {
						attachUpstreamOwners(ctx, client, dynClient, g, namespace, cjID, cjOwners, -1, 4, visitedOwners)
					}
				} else {
					attachUpstreamOwners(ctx, client, dynClient, g, namespace, jID, []metav1.OwnerReference{up}, 2, 4, visitedOwners)
				}
			}

		case "StatefulSet":
			stsID := topoNodeID("StatefulSet", namespace, ref.Name)
			stsStatus := "neutral"
			stsSubtitle := ""
			var stsOwners []metav1.OwnerReference
			if sts, stsErr := reader.getStatefulSet(ctx, namespace, ref.Name); stsErr == nil {
				desired := int32(1)
				if sts.Spec.Replicas != nil {
					desired = *sts.Spec.Replicas
				}
				stsStatus = "healthy"
				if desired == 0 {
					stsStatus = "neutral"
				} else if sts.Status.ReadyReplicas < desired {
					stsStatus = "warning"
				}
				stsSubtitle = fmt.Sprintf("%d/%d Ready", sts.Status.ReadyReplicas, desired)
				stsOwners = sts.OwnerReferences
			}
			g.addNode(TopologyNode{
				ID:        stsID,
				Kind:      "StatefulSet",
				Name:      ref.Name,
				Namespace: namespace,
				Status:    stsStatus,
				Subtitle:  stsSubtitle,
				Layer:     2,
			})
			g.addEdge(stsID, rootID, "manages")
			visitedOwners[stsID] = true
			if len(stsOwners) > 0 {
				attachUpstreamOwners(ctx, client, dynClient, g, namespace, stsID, stsOwners, -1, 4, visitedOwners)
			}

		case "DaemonSet":
			dsID := topoNodeID("DaemonSet", namespace, ref.Name)
			dsStatus := "neutral"
			dsSubtitle := ""
			var dsOwners []metav1.OwnerReference
			if ds, dsErr := reader.getDaemonSet(ctx, namespace, ref.Name); dsErr == nil {
				dsStatus = "healthy"
				if ds.Status.NumberReady < ds.Status.DesiredNumberScheduled {
					dsStatus = "warning"
				}
				dsSubtitle = fmt.Sprintf("%d/%d Ready", ds.Status.NumberReady, ds.Status.DesiredNumberScheduled)
				dsOwners = ds.OwnerReferences
			}
			g.addNode(TopologyNode{
				ID:        dsID,
				Kind:      "DaemonSet",
				Name:      ref.Name,
				Namespace: namespace,
				Status:    dsStatus,
				Subtitle:  dsSubtitle,
				Layer:     2,
			})
			g.addEdge(dsID, rootID, "manages")
			visitedOwners[dsID] = true
			if len(dsOwners) > 0 {
				attachUpstreamOwners(ctx, client, dynClient, g, namespace, dsID, dsOwners, -1, 4, visitedOwners)
			}

		default:
			attachUpstreamOwners(ctx, client, dynClient, g, namespace, rootID, []metav1.OwnerReference{ref}, 2, 4, visitedOwners)
		}
	}

	// 调度到的节点（Layer 5）
	if pod.Spec.NodeName != "" {
		nID := topoNodeID("Node", "", pod.Spec.NodeName)
		g.addNode(TopologyNode{
			ID:       nID,
			Kind:     "Node",
			Name:     pod.Spec.NodeName,
			Status:   "neutral",
			Subtitle: pod.Status.HostIP,
			Layer:    5,
		})
		g.addEdge(rootID, nID, "scheduled")
	}

	// 收集上游 Service（Layer 1）与 Ingress（Layer 0）
	matchedServices := make(map[string]string)
	if len(pod.Labels) > 0 {
		if svcList, sErr := reader.listServices(ctx, namespace, false); sErr == nil {
			for _, svc := range svcList {
				if len(svc.Spec.Selector) == 0 {
					continue
				}
				if !labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(pod.Labels)) {
					continue
				}
				sID := topoNodeID("Service", namespace, svc.Name)
				svcSub := string(svc.Spec.Type)
				if svc.Spec.ClusterIP != "" && svc.Spec.ClusterIP != "None" {
					svcSub = fmt.Sprintf("%s · %s", svc.Spec.Type, svc.Spec.ClusterIP)
				}
				g.addNode(TopologyNode{
					ID:        sID,
					Kind:      "Service",
					Name:      svc.Name,
					Namespace: namespace,
					Status:    "healthy",
					Subtitle:  svcSub,
					Layer:     1,
				})
				g.addEdge(sID, rootID, "selects")
				matchedServices[svc.Name] = sID
			}
		}
	}

	if len(matchedServices) > 0 {
		if ingList, iErr := reader.listIngresses(ctx, namespace, false); iErr == nil {
			for _, ing := range ingList {
				linkedSvcs := make(map[string]struct{})
				if ing.Spec.DefaultBackend != nil && ing.Spec.DefaultBackend.Service != nil {
					if _, ok := matchedServices[ing.Spec.DefaultBackend.Service.Name]; ok {
						linkedSvcs[ing.Spec.DefaultBackend.Service.Name] = struct{}{}
					}
				}
				hosts := make([]string, 0, len(ing.Spec.Rules))
				for _, rule := range ing.Spec.Rules {
					if rule.Host != "" {
						hosts = append(hosts, rule.Host)
					}
					if rule.HTTP == nil {
						continue
					}
					for _, path := range rule.HTTP.Paths {
						if path.Backend.Service != nil {
							if _, ok := matchedServices[path.Backend.Service.Name]; ok {
								linkedSvcs[path.Backend.Service.Name] = struct{}{}
							}
						}
					}
				}
				if len(linkedSvcs) == 0 {
					continue
				}
				ingID := topoNodeID("Ingress", namespace, ing.Name)
				g.addNode(TopologyNode{
					ID:        ingID,
					Kind:      "Ingress",
					Name:      ing.Name,
					Namespace: namespace,
					Status:    "healthy",
					Subtitle:  strings.Join(hosts, ", "),
					Layer:     0,
				})
				for svcName := range linkedSvcs {
					g.addEdge(ingID, matchedServices[svcName], "routes")
				}
			}
		}
	}

	// 下游 ConfigMap / Secret / PVC 依赖（Layer 5）
	attachPodSpecDependencies(g, rootID, namespace, &pod.Spec)

	return g.build(rootID), nil
}

func isOwnedBy(refs []metav1.OwnerReference, uid types.UID) bool {
	for _, ref := range refs {
		if ref.UID == uid {
			return true
		}
	}
	return false
}

// attachUpstreamOwners 沿 OwnerReferences 向上递归追溯上游资源（如 CRD LLMInferenceService / InferenceService / Rollout 等）。
// 当提供 dynClient 且集群 Discovery 可解析该资源时，自动补全其真实状态并继续向上追溯多层 OwnerReferences；
// 若无动态客户端或无权读取对应 CRD，则平滑降级为展示 OwnerReference 中的 Kind/Name/APIVersion。
func attachUpstreamOwners(
	ctx context.Context,
	client kubernetes.Interface,
	dynClient dynamic.Interface,
	g *topologyGraphBuilder,
	namespace string,
	childID string,
	refs []metav1.OwnerReference,
	layer int,
	remainingDepth int,
	visited map[string]bool,
) {
	if remainingDepth <= 0 || len(refs) == 0 {
		return
	}
	for _, ref := range refs {
		ownerKind := strings.TrimSpace(ref.Kind)
		ownerName := strings.TrimSpace(ref.Name)
		if ownerKind == "" || ownerName == "" {
			continue
		}
		ownerNS := namespace
		ownerStatus := "neutral"
		ownerSubtitle := strings.TrimSpace(ref.APIVersion)
		ownerCRDName := ""
		ownerCRDVersion := ""
		var nextOwners []metav1.OwnerReference

		if dynClient != nil && client != nil && ref.APIVersion != "" {
			if gvr, namespaced, ok := resolveOwnerGVR(client, ref.APIVersion, ownerKind); ok {
				if gvr.Group != "" {
					ownerCRDName = gvr.Resource + "." + gvr.Group
					ownerCRDVersion = gvr.Version
				}
				var resClient dynamic.ResourceInterface
				if namespaced && namespace != "" {
					resClient = dynClient.Resource(gvr).Namespace(namespace)
				} else {
					ownerNS = ""
					resClient = dynClient.Resource(gvr)
				}
				if obj, err := resClient.Get(ctx, ownerName, metav1.GetOptions{}); err == nil {
					if rawStatus := extractCustomObjectStatus(obj); rawStatus != "" {
						ownerStatus = crTopologyStatus(rawStatus)
						ownerSubtitle = fmt.Sprintf("%s · %s", rawStatus, ref.APIVersion)
					}
					nextOwners = obj.GetOwnerReferences()
				}
			}
		}

		ownerID := topoNodeID(ownerKind, ownerNS, ownerName)
		g.addNode(TopologyNode{
			ID:         ownerID,
			Kind:       ownerKind,
			Name:       ownerName,
			Namespace:  ownerNS,
			Status:     ownerStatus,
			Subtitle:   ownerSubtitle,
			Layer:      layer,
			CRDName:    ownerCRDName,
			CRDVersion: ownerCRDVersion,
		})
		g.addEdge(ownerID, childID, "owns")

		if visited[ownerID] {
			continue
		}
		visited[ownerID] = true
		if len(nextOwners) > 0 {
			nextLayer := layer - 1
			if layer >= 0 {
				nextLayer = -1
			}
			attachUpstreamOwners(ctx, client, dynClient, g, namespace, ownerID, nextOwners, nextLayer, remainingDepth-1, visited)
		}
	}
}

func resolveOwnerGVR(client kubernetes.Interface, apiVersion, kind string) (schema.GroupVersionResource, bool, bool) {
	gv, err := schema.ParseGroupVersion(apiVersion)
	if err != nil {
		return schema.GroupVersionResource{}, false, false
	}
	resList, err := client.Discovery().ServerResourcesForGroupVersion(apiVersion)
	if err != nil || resList == nil {
		return schema.GroupVersionResource{}, false, false
	}
	for _, r := range resList.APIResources {
		if r.Kind == kind && !strings.Contains(r.Name, "/") {
			return gv.WithResource(r.Name), r.Namespaced, true
		}
	}
	return schema.GroupVersionResource{}, false, false
}

func attachPodSpecDependencies(g *topologyGraphBuilder, sourceID, namespace string, spec *corev1.PodSpec) {
	if spec == nil {
		return
	}
	addDep := func(kind, depName, edgeLabel string) {
		depName = strings.TrimSpace(depName)
		if depName == "" {
			return
		}
		id := topoNodeID(kind, namespace, depName)
		g.addNode(TopologyNode{
			ID:        id,
			Kind:      kind,
			Name:      depName,
			Namespace: namespace,
			Status:    "neutral",
			Layer:     5,
		})
		g.addEdge(sourceID, id, edgeLabel)
	}

	for _, vol := range spec.Volumes {
		if vol.ConfigMap != nil {
			addDep("ConfigMap", vol.ConfigMap.Name, "mounts")
		}
		if vol.Secret != nil {
			addDep("Secret", vol.Secret.SecretName, "mounts")
		}
		if vol.PersistentVolumeClaim != nil {
			addDep("PVC", vol.PersistentVolumeClaim.ClaimName, "mounts")
		}
	}
	for _, ips := range spec.ImagePullSecrets {
		addDep("Secret", ips.Name, "pullSecret")
	}
	allContainers := make([]corev1.Container, 0, len(spec.InitContainers)+len(spec.Containers))
	allContainers = append(allContainers, spec.InitContainers...)
	allContainers = append(allContainers, spec.Containers...)
	for _, c := range allContainers {
		for _, ef := range c.EnvFrom {
			if ef.ConfigMapRef != nil {
				addDep("ConfigMap", ef.ConfigMapRef.Name, "env")
			}
			if ef.SecretRef != nil {
				addDep("Secret", ef.SecretRef.Name, "env")
			}
		}
		for _, env := range c.Env {
			if env.ValueFrom == nil {
				continue
			}
			if env.ValueFrom.ConfigMapKeyRef != nil {
				addDep("ConfigMap", env.ValueFrom.ConfigMapKeyRef.Name, "env")
			}
			if env.ValueFrom.SecretKeyRef != nil {
				addDep("Secret", env.ValueFrom.SecretKeyRef.Name, "env")
			}
		}
	}
}
