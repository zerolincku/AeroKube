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
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

// TopologyNode 表示资源关系拓扑图中的单个 Kubernetes 对象节点。
type TopologyNode struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Status    string `json:"status"` // healthy | warning | error | neutral
	Subtitle  string `json:"subtitle,omitempty"`
	Layer     int    `json:"layer"` // 0=Ingress, 1=Service, 2=Workload, 3=Controller(RS/Job), 4=Pod, 5=Dependencies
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
) (WorkloadTopology, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return WorkloadTopology{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return WorkloadTopology{}, fmt.Errorf("workload name is required")
	}

	g := newTopologyGraphBuilder()
	var (
		rootID         string
		rootUID        types.UID
		podTemplate    *corev1.PodTemplateSpec
		controllerUIDs = make(map[types.UID]string) // UID -> nodeID
	)

	switch kind {
	case WorkloadKindDeployments:
		dep, err := client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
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

		if rsList, rsErr := client.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{}); rsErr == nil {
			for i := range rsList.Items {
				rs := &rsList.Items[i]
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
		sts, err := client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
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
		ds, err := client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadTopology{}, err
		}
		status := "healthy"
		if ds.Status.NumberReady < ds.Status.DesiredNumberScheduled {
			status = "warning"
		}
		rootID = topoNodeID("DaemonSet", namespace, ds.Name)
		rootUID = ds.UID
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
		job, err := client.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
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
		cj, err := client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return WorkloadTopology{}, err
		}
		status := "healthy"
		if cj.Spec.Suspend != nil && *cj.Spec.Suspend {
			status = "neutral"
		}
		rootID = topoNodeID("CronJob", namespace, cj.Name)
		rootUID = cj.UID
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
		if jobList, jErr := client.BatchV1().Jobs(namespace).List(ctx, metav1.ListOptions{}); jErr == nil {
			ownedJobs := make([]int, 0)
			for i := range jobList.Items {
				if isOwnedBy(jobList.Items[i].OwnerReferences, rootUID) {
					ownedJobs = append(ownedJobs, i)
				}
			}
			slices.SortFunc(ownedJobs, func(i, j int) int {
				return jobList.Items[j].CreationTimestamp.Compare(jobList.Items[i].CreationTimestamp.Time)
			})
			if len(ownedJobs) > 5 {
				ownedJobs = ownedJobs[:5]
			}
			for _, idx := range ownedJobs {
				job := &jobList.Items[idx]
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
	if podList, pErr := client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{}); pErr == nil {
		for i := range podList.Items {
			pod := &podList.Items[i]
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
			pStatus := "healthy"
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
	if svcList, sErr := client.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{}); sErr == nil {
		for i := range svcList.Items {
			svc := &svcList.Items[i]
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
		if ingList, iErr := client.NetworkingV1().Ingresses(namespace).List(ctx, metav1.ListOptions{}); iErr == nil {
			for i := range ingList.Items {
				ing := &ingList.Items[i]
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

	// 收集下游配置与存储依赖（ConfigMap / Secret / PVC，Layer 5）
	if podTemplate != nil {
		attachPodSpecDependencies(g, rootID, namespace, &podTemplate.Spec)
	}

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
