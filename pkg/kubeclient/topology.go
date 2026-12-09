package kubeclient

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	maxCRDTopoClusterScopedListLimit  int64 = 500
	maxCRDTopoClusterScopedTotalItems int   = 10000
	maxCRDTopoPods                    int   = 20
	maxTopologyNodes                  int   = 150
)

var (
	workloadPodTopoStatus = map[string]string{"running": "healthy", "succeeded": "healthy", "pending": "warning", "containercreating": "warning", "terminating": "warning", "init": "warning"}
	crdPodTopoStatus      = map[corev1.PodPhase]string{corev1.PodFailed: "error", corev1.PodPending: "warning", corev1.PodSucceeded: "neutral"}
	workloadPrewarmMap    = map[WorkloadKind][]CacheResource{
		WorkloadKindDeployments:  {CacheResourcePods, CacheResourceServices, CacheResourceIngresses, CacheResourceDeployments, CacheResourceReplicaSets},
		WorkloadKindStatefulSets: {CacheResourcePods, CacheResourceServices, CacheResourceIngresses, CacheResourceStatefulSets},
		WorkloadKindDaemonSets:   {CacheResourcePods, CacheResourceServices, CacheResourceIngresses, CacheResourceDaemonSets},
		WorkloadKindJobs:         {CacheResourcePods, CacheResourceServices, CacheResourceIngresses, CacheResourceJobs},
		WorkloadKindCronJobs:     {CacheResourcePods, CacheResourceServices, CacheResourceIngresses, CacheResourceCronJobs, CacheResourceJobs},
	}
)

type (
	// TopologyNode 表示资源关系拓扑图中的单个 Kubernetes 对象节点。
	TopologyNode struct {
		ID         string `json:"id"`
		Kind       string `json:"kind"`
		Name       string `json:"name"`
		Namespace  string `json:"namespace,omitempty"`
		Status     string `json:"status"`
		Subtitle   string `json:"subtitle,omitempty"`
		Layer      int    `json:"layer"`
		CRDName    string `json:"crd_name,omitempty"`
		CRDVersion string `json:"crd_version,omitempty"`
	}
	// TopologyEdge 表示拓扑图中两个资源之间的有向依赖关系。
	TopologyEdge struct {
		Source string `json:"source"`
		Target string `json:"target"`
		Label  string `json:"label,omitempty"`
	}
	// WorkloadTopology 汇总以指定工作负载为中心的多层资源关系拓扑图。
	WorkloadTopology struct {
		RootID    string         `json:"root_id"`
		Nodes     []TopologyNode `json:"nodes"`
		Edges     []TopologyEdge `json:"edges"`
		Truncated bool           `json:"truncated,omitempty"`
	}
	topologyGraphBuilder struct {
		nodeMap   map[string]TopologyNode
		edgeSet   map[string]TopologyEdge
		maxNodes  int
		truncated bool
	}
	topoReader struct {
		client      kubernetes.Interface
		cache       *ClusterCache
		mu          sync.Mutex
		prewarmDone map[CacheResource]bool
	}
	k8sListPtr[L any] interface {
		*L
		runtime.Object
		metav1.ListInterface
	}
	metaObjPtr[T any] interface {
		*T
		metav1.Object
	}
)

func newTopoGraph() *topologyGraphBuilder {
	return &topologyGraphBuilder{
		nodeMap:  make(map[string]TopologyNode),
		edgeSet:  make(map[string]TopologyEdge),
		maxNodes: maxTopologyNodes,
	}
}
func topoNodeID(kind, ns, name string) string {
	return cond(ns == "", kind+"/"+name, kind+"/"+ns+"/"+name)
}
func (b *topologyGraphBuilder) addNode(n TopologyNode) string {
	n.ID = cmp.Or(n.ID, topoNodeID(n.Kind, n.Namespace, n.Name))
	if _, ok := b.nodeMap[n.ID]; !ok {
		if b.maxNodes > 0 && len(b.nodeMap) >= b.maxNodes {
			b.truncated = true
			return ""
		}
		b.nodeMap[n.ID] = n
	}
	return n.ID
}
func (b *topologyGraphBuilder) add(kind, ns, name, status, sub string, layer int) string {
	return b.addNode(TopologyNode{Kind: kind, Name: name, Namespace: ns, Status: status, Subtitle: sub, Layer: layer})
}
func (b *topologyGraphBuilder) addEdge(src, dst, label string) {
	if src != "" && dst != "" && src != dst {
		if _, ok1 := b.nodeMap[src]; !ok1 {
			return
		}
		if _, ok2 := b.nodeMap[dst]; !ok2 {
			return
		}
		if key := src + "->" + dst + ":" + label; b.edgeSet[key] == (TopologyEdge{}) {
			b.edgeSet[key] = TopologyEdge{src, dst, label}
		}
	}
}
func (b *topologyGraphBuilder) build(rootID string) WorkloadTopology {
	nodes, edges := make([]TopologyNode, 0, len(b.nodeMap)), make([]TopologyEdge, 0, len(b.edgeSet))
	for _, n := range b.nodeMap {
		nodes = append(nodes, n)
	}
	for _, e := range b.edgeSet {
		edges = append(edges, e)
	}
	slices.SortFunc(nodes, func(a, c TopologyNode) int {
		return cmp.Or(cmp.Compare(a.Layer, c.Layer), cmp.Compare(a.Kind, c.Kind), cmp.Compare(a.Name, c.Name))
	})
	slices.SortFunc(edges, func(a, c TopologyEdge) int {
		return cmp.Or(cmp.Compare(a.Source, c.Source), cmp.Compare(a.Target, c.Target), cmp.Compare(a.Label, c.Label))
	})
	return WorkloadTopology{RootID: rootID, Nodes: nodes, Edges: edges, Truncated: b.truncated}
}
func newTopoReader(c kubernetes.Interface, cc *ClusterCache) *topoReader {
	return &topoReader{client: c, cache: cc, prewarmDone: make(map[CacheResource]bool)}
}
func (r *topoReader) prewarm(ctx context.Context, resources ...CacheResource) {
	if r == nil || r.cache == nil || len(resources) == 0 {
		return
	}
	r.mu.Lock()
	for _, res := range resources {
		r.prewarmDone[res] = true
	}
	r.mu.Unlock()
	_ = r.cache.EnsureSynced(ctx, resources...)
}
func (r *topoReader) canReadCache(ctx context.Context, ns string, res CacheResource) bool {
	if r == nil || r.cache == nil || r.cache.isStale(ns, res) {
		return false
	}
	if r.cache.hasSynced(res) {
		return true
	}
	r.mu.Lock()
	tried := r.prewarmDone[res]
	r.prewarmDone[res] = true
	r.mu.Unlock()
	return !tried && r.cache.EnsureSynced(ctx, res) == nil
}
func topoGet[T any](ctx context.Context, r *topoReader, res CacheResource, ns, name string, g k8sGetter[T]) (*T, error) {
	if r.canReadCache(ctx, ns, res) {
		if obj, ok := getFromCache[T](r.cache, res, ns, name); ok {
			return obj, nil
		}
	}
	return g.Get(ctx, name, metav1.GetOptions{})
}
func topoList[T, L any, PL k8sListPtr[L]](ctx context.Context, r *topoReader, res CacheResource, ns string, cs bool, lister k8sLister[L]) ([]*T, error) {
	if res != "" && r.canReadCache(ctx, ns, res) {
		if items, err := listFromCache[T](r.cache, res, ns, labels.Everything()); err == nil {
			return items, nil
		}
	}
	var all []*T
	for token := ""; len(all) < maxCRDTopoClusterScopedTotalItems; {
		list, err := lister.List(ctx, metav1.ListOptions{Continue: token, ResourceVersion: cond(token == "", "0", ""), Limit: cond(cs, maxCRDTopoClusterScopedListLimit, 0)})
		if err != nil {
			return all, err
		}
		objs, _ := apimeta.ExtractList(PL(list))
		for _, o := range objs {
			if typed, ok := any(o).(*T); ok {
				all = append(all, typed)
			}
		}
		next := PL(list).GetContinue()
		if !cs || next == "" || len(objs) == 0 {
			break
		}
		token = next
	}
	return all[:min(len(all), maxCRDTopoClusterScopedTotalItems)], nil
}
func topoTask[T, L any, PL k8sListPtr[L]](ctx context.Context, r *topoReader, res CacheResource, ns string, cs bool, lister k8sLister[L], dst *[]*T) func() {
	return func() { *dst, _ = topoList[T, L, PL](ctx, r, res, ns, cs, lister) }
}
func topoReplicaNode(g *topologyGraphBuilder, kind, ns, name string, ready, desired int32, zeroNeutral bool, layer int) string {
	return g.add(kind, ns, name, cond(zeroNeutral && desired == 0, "neutral", cond(ready < desired, "warning", "healthy")), fmt.Sprintf("%d/%d Ready", ready, desired), layer)
}
func topoJobStatus(j *batchv1.Job) string {
	return cond(j.Status.Failed > 0 && j.Status.Succeeded == 0, "error", cond(j.Status.Active > 0, "warning", "healthy"))
}
func topoAddObj(g *topologyGraphBuilder, obj any) string {
	switch o := obj.(type) {
	case *appsv1.Deployment:
		return topoReplicaNode(g, "Deployment", o.Namespace, o.Name, o.Status.ReadyReplicas, derefOr(o.Spec.Replicas, 1), true, 2)
	case *appsv1.StatefulSet:
		return topoReplicaNode(g, "StatefulSet", o.Namespace, o.Name, o.Status.ReadyReplicas, derefOr(o.Spec.Replicas, 1), true, 2)
	case *appsv1.DaemonSet:
		return topoReplicaNode(g, "DaemonSet", o.Namespace, o.Name, o.Status.NumberReady, o.Status.DesiredNumberScheduled, false, 2)
	case *appsv1.ReplicaSet:
		return topoReplicaNode(g, "ReplicaSet", o.Namespace, o.Name, o.Status.ReadyReplicas, derefOr(o.Spec.Replicas, 0), false, 3)
	case *batchv1.Job:
		return g.add("Job", o.Namespace, o.Name, topoJobStatus(o), fmt.Sprintf("Succeeded %d / Active %d", o.Status.Succeeded, o.Status.Active), 2)
	case *batchv1.CronJob:
		return g.add("CronJob", o.Namespace, o.Name, cond(ptrTrue(o.Spec.Suspend), "neutral", "healthy"), o.Spec.Schedule, 2)
	case *corev1.ConfigMap:
		return g.add("ConfigMap", o.Namespace, o.Name, "neutral", "", 5)
	case *corev1.Secret:
		return g.add("Secret", o.Namespace, o.Name, "neutral", "", 5)
	case *corev1.PersistentVolumeClaim:
		return g.add("PVC", o.Namespace, o.Name, "neutral", "", 5)
	}
	return ""
}
func topoServiceNode(g *topologyGraphBuilder, svc *corev1.Service, layer int) string {
	return g.add("Service", svc.Namespace, svc.Name, "healthy", cond(svc.Spec.ClusterIP != "" && svc.Spec.ClusterIP != "None", fmt.Sprintf("%s · %s", svc.Spec.Type, svc.Spec.ClusterIP), string(svc.Spec.Type)), layer)
}
func topoPodStatusWorkload(_ *corev1.Pod, disp string) string {
	return cmp.Or(workloadPodTopoStatus[strings.ToLower(disp)], "error")
}
func topoAddPodAndNode(g *topologyGraphBuilder, pod *corev1.Pod, statusFn func(*corev1.Pod, string) string) string {
	disp := computePodDisplayStatus(pod)
	pID := g.add("Pod", pod.Namespace, pod.Name, statusFn(pod, disp), cond(pod.Status.PodIP != "", fmt.Sprintf("%s · %s", disp, pod.Status.PodIP), disp), 4)
	if pod.Spec.NodeName != "" {
		g.addEdge(pID, g.add("Node", "", pod.Spec.NodeName, "neutral", pod.Status.HostIP, 5), "scheduled")
	}
	return pID
}
func topoAttachReplicaSets(g *topologyGraphBuilder, rsList []*appsv1.ReplicaSet, parentOf func(*appsv1.ReplicaSet) string, ownerUIDs map[types.UID]string) {
	for _, rs := range rsList {
		if parentID := parentOf(rs); parentID != "" && (derefOr(rs.Spec.Replicas, 0) != 0 || rs.Status.Replicas != 0) {
			rsID := topoAddObj(g, rs)
			g.addEdge(parentID, rsID, "manages")
			ownerUIDs[rs.UID] = rsID
		}
	}
}
func topoAttachPods(g *topologyGraphBuilder, podList []*corev1.Pod, ownerUIDs map[types.UID]string, statusFn func(*corev1.Pod, string) string, stopAtLimit, withDeps bool) []*corev1.Pod {
	var matched []*corev1.Pod
	podCap := cond(stopAtLimit, maxCRDTopoPods, maxTopologyNodes)
	for _, pod := range podList {
		if ownerID := findOwnerNodeID(pod.OwnerReferences, ownerUIDs); ownerID != "" {
			if stopAtLimit && len(matched) >= maxCRDTopoPods {
				g.truncated = true
				break
			}
			matched = append(matched, pod)
			if len(matched) <= podCap {
				pID := topoAddPodAndNode(g, pod, statusFn)
				if pID == "" {
					g.truncated = true
					continue
				}
				g.addEdge(ownerID, pID, "manages")
				if withDeps {
					attachPodSpecDependencies(g, pID, pod.Namespace, &pod.Spec)
				}
			} else {
				g.truncated = true
			}
		}
	}
	return matched
}
func topoAttachIngresses(g *topologyGraphBuilder, ingList []*networkingv1.Ingress, matchedServices map[string]string, svcKey func(ingNS, svcName string) string, ownedFallbackRootID string, isOwned func(*networkingv1.Ingress) bool) {
	for _, ing := range ingList {
		owned, linked, hosts := isOwned != nil && isOwned(ing), make(map[string]bool), make([]string, 0, len(ing.Spec.Rules))
		addSvc := func(svc *networkingv1.IngressServiceBackend) {
			if svc != nil {
				if k := svcKey(ing.Namespace, svc.Name); matchedServices[k] != "" {
					linked[k] = true
				}
			}
		}
		if ing.Spec.DefaultBackend != nil {
			addSvc(ing.Spec.DefaultBackend.Service)
		}
		for _, rule := range ing.Spec.Rules {
			if rule.Host != "" {
				hosts = append(hosts, rule.Host)
			}
			if rule.HTTP != nil {
				for _, p := range rule.HTTP.Paths {
					addSvc(p.Backend.Service)
				}
			}
		}
		if owned || len(linked) > 0 {
			ingID := g.add("Ingress", ing.Namespace, ing.Name, "healthy", strings.Join(hosts, ", "), 0)
			if owned && len(linked) == 0 && ownedFallbackRootID != "" {
				g.addEdge(ingID, ownedFallbackRootID, "routes")
			}
			for k := range linked {
				g.addEdge(ingID, matchedServices[k], "routes")
			}
		}
	}
}
func topoAttachServicesAndIngresses(ctx context.Context, r *topoReader, dyn dynamic.Interface, g *topologyGraphBuilder, ns, rootID string, matchSvc func(labels.Selector) bool) {
	matchedServices := make(map[string]string)
	if svcList, err := topoList[corev1.Service](ctx, r, CacheResourceServices, ns, false, r.client.CoreV1().Services(ns)); err == nil {
		for _, svc := range svcList {
			if len(svc.Spec.Selector) > 0 && matchSvc(labels.SelectorFromSet(svc.Spec.Selector)) {
				sID := topoServiceNode(g, svc, 1)
				g.addEdge(sID, rootID, "selects")
				matchedServices[svc.Name] = sID
			}
		}
	}
	if len(matchedServices) > 0 {
		if ingList, err := topoList[networkingv1.Ingress](ctx, r, CacheResourceIngresses, ns, false, r.client.NetworkingV1().Ingresses(ns)); err == nil {
			topoAttachIngresses(g, ingList, matchedServices, func(_, svcName string) string { return svcName }, "", nil)
		}
		if dyn != nil {
			topoAttachGatewayAPI(ctx, dyn, g, ns, matchedServices)
		}
	}
}

func listGatewayObjects(ctx context.Context, dyn dynamic.Interface, resource, ns string) ([]unstructured.Unstructured, string) {
	for _, ver := range []string{"v1", "v1beta1"} {
		gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: ver, Resource: resource}
		var ri dynamic.ResourceInterface = dyn.Resource(gvr)
		if ns != "" {
			ri = dyn.Resource(gvr).Namespace(ns)
		}
		if list, err := ri.List(ctx, metav1.ListOptions{}); err == nil && list != nil {
			return list.Items, ver
		} else if err != nil && !apierrors.IsNotFound(err) && !apierrors.IsForbidden(err) && !apierrors.IsMethodNotSupported(err) {
			continue
		}
	}
	return nil, ""
}

func getGatewayObject(ctx context.Context, dyn dynamic.Interface, resource, ver, ns, name string) (*unstructured.Unstructured, string) {
	versions := []string{"v1", "v1beta1"}
	if ver != "" {
		versions = []string{ver, "v1", "v1beta1"}
	}
	for _, v := range versions {
		gvr := schema.GroupVersionResource{Group: GatewayAPIGroup, Version: v, Resource: resource}
		var ri dynamic.ResourceInterface = dyn.Resource(gvr)
		if ns != "" {
			ri = dyn.Resource(gvr).Namespace(ns)
		}
		if obj, err := ri.Get(ctx, name, metav1.GetOptions{}); err == nil && obj != nil {
			return obj, v
		}
	}
	return nil, ""
}

func gatewayCondTrue(obj map[string]any, condType string, statusPath ...string) bool {
	var conds []map[string]any
	if len(statusPath) == 0 {
		conds = uMaps(obj, "status", "conditions")
	} else {
		conds = uMaps(obj, statusPath...)
	}
	for _, c := range conds {
		if strings.EqualFold(uStr(c, "type"), condType) {
			return strings.EqualFold(uStr(c, "status"), "True")
		}
	}
	return false
}

func topoAttachGatewayAPI(ctx context.Context, dyn dynamic.Interface, g *topologyGraphBuilder, ns string, matchedServices map[string]string) {
	hrItems, ver := listGatewayObjects(ctx, dyn, "httproutes", ns)
	if len(hrItems) == 0 {
		return
	}
	gatewayCache := make(map[string]*unstructured.Unstructured)
	gatewayClassCache := make(map[string]*unstructured.Unstructured)
	for i := range hrItems {
		hr := &hrItems[i]
		linkedSvcs := make([]string, 0)
		for _, rule := range uMaps(hr.Object, "spec", "rules") {
			for _, br := range uMaps(rule, "backendRefs") {
				kind := cmp.Or(uStr(br, "kind"), "Service")
				bNS := cmp.Or(uStr(br, "namespace"), hr.GetNamespace())
				bName := uStr(br, "name")
				if strings.EqualFold(kind, "Service") && bNS == ns && matchedServices[bName] != "" {
					linkedSvcs = append(linkedSvcs, bName)
				}
			}
		}
		if len(linkedSvcs) == 0 {
			continue
		}
		hostnames, _, _ := unstructured.NestedStringSlice(hr.Object, "spec", "hostnames")
		hrStatus := "healthy"
		for _, p := range uMaps(hr.Object, "status", "parents") {
			for _, c := range uMaps(p, "conditions") {
				if strings.EqualFold(uStr(c, "status"), "False") {
					hrStatus = "warning"
				}
			}
		}
		hrID := g.add("HTTPRoute", hr.GetNamespace(), hr.GetName(), hrStatus, strings.Join(hostnames, ", "), 0)
		if hrID == "" {
			continue
		}
		for _, svcName := range linkedSvcs {
			g.addEdge(hrID, matchedServices[svcName], "routes")
		}
		for _, pr := range uMaps(hr.Object, "spec", "parentRefs") {
			prKind := cmp.Or(uStr(pr, "kind"), "Gateway")
			prGroup := cmp.Or(uStr(pr, "group"), GatewayAPIGroup)
			if !strings.EqualFold(prKind, "Gateway") || prGroup != GatewayAPIGroup {
				continue
			}
			gwName := strings.TrimSpace(uStr(pr, "name"))
			if gwName == "" {
				continue
			}
			gwNS := cmp.Or(strings.TrimSpace(uStr(pr, "namespace")), hr.GetNamespace())
			gwKey := gwNS + "/" + gwName
			gwObj, ok := gatewayCache[gwKey]
			if !ok {
				gwObj, _ = getGatewayObject(ctx, dyn, "gateways", ver, gwNS, gwName)
				gatewayCache[gwKey] = gwObj
			}
			gwStatus, gwSub, gcName := "neutral", "", ""
			if gwObj != nil {
				gcName = strings.TrimSpace(uStr(gwObj.Object, "spec", "gatewayClassName"))
				gwSub = gcName
				if gatewayCondTrue(gwObj.Object, "Programmed") || gatewayCondTrue(gwObj.Object, "Accepted") {
					gwStatus = "healthy"
				} else if len(uMaps(gwObj.Object, "status", "conditions")) > 0 {
					gwStatus = "warning"
				}
			}
			gwID := g.add("Gateway", gwNS, gwName, gwStatus, gwSub, -1)
			g.addEdge(gwID, hrID, "attaches")
			if gcName != "" && gwID != "" {
				gcObj, ok := gatewayClassCache[gcName]
				if !ok {
					gcObj, _ = getGatewayObject(ctx, dyn, "gatewayclasses", ver, "", gcName)
					gatewayClassCache[gcName] = gcObj
				}
				gcStatus, gcSub := "neutral", ""
				if gcObj != nil {
					gcSub = uStr(gcObj.Object, "spec", "controllerName")
					if gatewayCondTrue(gcObj.Object, "Accepted") {
						gcStatus = "healthy"
					} else if len(uMaps(gcObj.Object, "status", "conditions")) > 0 {
						gcStatus = "warning"
					}
				}
				gcID := g.add("GatewayClass", "", gcName, gcStatus, gcSub, -2)
				g.addEdge(gcID, gwID, "implements")
			}
		}
	}
}

func workloadScaleTargetKind(kind WorkloadKind) string {
	switch kind {
	case WorkloadKindDeployments:
		return "Deployment"
	case WorkloadKindStatefulSets:
		return "StatefulSet"
	case WorkloadKindDaemonSets:
		return "DaemonSet"
	default:
		return ""
	}
}

func topoAttachWorkloadGovernance(ctx context.Context, c kubernetes.Interface, g *topologyGraphBuilder, ns string, kind WorkloadKind, name, rootID string, podTemplate *corev1.PodTemplateSpec, matchedPods []*corev1.Pod) {
	if targetKind := workloadScaleTargetKind(kind); targetKind != "" {
		if hpaList, err := c.AutoscalingV2().HorizontalPodAutoscalers(ns).List(ctx, metav1.ListOptions{}); err == nil && hpaList != nil {
			for i := range hpaList.Items {
				hpa := &hpaList.Items[i]
				if strings.EqualFold(hpa.Spec.ScaleTargetRef.Kind, targetKind) && hpa.Spec.ScaleTargetRef.Name == name {
					status := "healthy"
					for _, condItem := range hpa.Status.Conditions {
						if condItem.Type == autoscalingv2.AbleToScale && condItem.Status == corev1.ConditionFalse {
							status = "warning"
						}
					}
					sub := fmt.Sprintf("%d/%d · min %d max %d", hpa.Status.CurrentReplicas, hpa.Status.DesiredReplicas, derefOr(hpa.Spec.MinReplicas, 1), hpa.Spec.MaxReplicas)
					hpaID := g.add("HorizontalPodAutoscaler", hpa.Namespace, hpa.Name, status, sub, 1)
					g.addEdge(hpaID, rootID, "scales")
				}
			}
		}
	}
	if pdbList, err := c.PolicyV1().PodDisruptionBudgets(ns).List(ctx, metav1.ListOptions{}); err == nil && pdbList != nil {
		for i := range pdbList.Items {
			pdb := &pdbList.Items[i]
			if pdb.Spec.Selector == nil {
				continue
			}
			sel, selErr := metav1.LabelSelectorAsSelector(pdb.Spec.Selector)
			if selErr != nil || sel.Empty() || sel == labels.Nothing() {
				continue
			}
			matches := (podTemplate != nil && len(podTemplate.Labels) > 0 && sel.Matches(labels.Set(podTemplate.Labels))) ||
				slices.ContainsFunc(matchedPods, func(p *corev1.Pod) bool { return sel.Matches(labels.Set(p.Labels)) })
			if matches {
				status := cond(pdb.Status.DisruptionsAllowed > 0, "healthy", "warning")
				sub := fmt.Sprintf("allowed %d · %d/%d", pdb.Status.DisruptionsAllowed, pdb.Status.CurrentHealthy, pdb.Status.DesiredHealthy)
				if pdb.Spec.MinAvailable != nil {
					sub = fmt.Sprintf("min %s · allowed %d", pdb.Spec.MinAvailable.String(), pdb.Status.DisruptionsAllowed)
				} else if pdb.Spec.MaxUnavailable != nil {
					sub = fmt.Sprintf("maxUnavail %s · allowed %d", pdb.Spec.MaxUnavailable.String(), pdb.Status.DisruptionsAllowed)
				}
				pdbID := g.add("PodDisruptionBudget", pdb.Namespace, pdb.Name, status, sub, 1)
				g.addEdge(pdbID, rootID, "protects")
			}
		}
	}
}

func topoAttachStatefulSetPVCs(ctx context.Context, r *topoReader, g *topologyGraphBuilder, ns, rootID string, sts *appsv1.StatefulSet) {
	if sts == nil || len(sts.Spec.VolumeClaimTemplates) == 0 {
		return
	}
	pvcList, err := topoList[corev1.PersistentVolumeClaim](ctx, r, CacheResourcePVCs, ns, false, r.client.CoreV1().PersistentVolumeClaims(ns))
	if err != nil {
		return
	}
	for i := range sts.Spec.VolumeClaimTemplates {
		vct := &sts.Spec.VolumeClaimTemplates[i]
		prefix := vct.Name + "-" + sts.Name + "-"
		for _, pvc := range pvcList {
			if strings.HasPrefix(pvc.Name, prefix) {
				status := cond(pvc.Status.Phase == corev1.ClaimBound, "healthy", cond(pvc.Status.Phase == corev1.ClaimLost, "error", "warning"))
				sub := cmp.Or(quantityString(pvc.Status.Capacity, corev1.ResourceStorage), quantityString(pvc.Spec.Resources.Requests, corev1.ResourceStorage))
				pvcID := g.add("PVC", pvc.Namespace, pvc.Name, status, sub, 5)
				g.addEdge(rootID, pvcID, "claimTemplate")
			}
		}
	}
}
func firstDynClient(dynClients []dynamic.Interface) dynamic.Interface {
	if len(dynClients) > 0 {
		return dynClients[0]
	}
	return nil
}
func topoLoadRoot[T any, PT metaObjPtr[T]](ctx context.Context, r *topoReader, g *topologyGraphBuilder, res CacheResource, ns, name string, getter k8sGetter[T], uids map[types.UID]string, tplOf func(PT) *corev1.PodTemplateSpec) (PT, string, []metav1.OwnerReference, *corev1.PodTemplateSpec, error) {
	obj, err := topoGet(ctx, r, res, ns, name, getter)
	if err != nil {
		return nil, "", nil, nil, err
	}
	pt := PT(obj)
	id := topoAddObj(g, obj)
	if uids != nil {
		uids[pt.GetUID()] = id
	}
	return pt, id, pt.GetOwnerReferences(), tplOf(pt), nil
}

// GetWorkloadTopology 构建以指定工作负载为中心的多层资源关系拓扑图。
func GetWorkloadTopology(ctx context.Context, c kubernetes.Interface, ns string, kind WorkloadKind, name string, dynClients ...dynamic.Interface) (WorkloadTopology, error) {
	return GetWorkloadTopologyWithCache(ctx, c, nil, ns, kind, name, dynClients...)
}

// GetWorkloadTopologyWithCache 优先通过 Per-Cluster Informer 缓存构建工作负载关系拓扑。
func GetWorkloadTopologyWithCache(ctx context.Context, c kubernetes.Interface, cc *ClusterCache, ns string, kind WorkloadKind, name string, dynClients ...dynamic.Interface) (WorkloadTopology, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadTopology{}, err
	}
	if name = strings.TrimSpace(name); name == "" {
		return WorkloadTopology{}, fmt.Errorf("workload name is required")
	}
	r, g, controllerUIDs := newTopoReader(c, cc), newTopoGraph(), make(map[types.UID]string)
	r.prewarm(ctx, workloadPrewarmMap[kind]...)
	var rootID string
	var rootOwners []metav1.OwnerReference
	var podTemplate *corev1.PodTemplateSpec
	var err error
	dyn := firstDynClient(dynClients)
	var stsObj *appsv1.StatefulSet
	switch kind {
	case WorkloadKindDeployments:
		var dep *appsv1.Deployment
		if dep, rootID, rootOwners, podTemplate, err = topoLoadRoot(ctx, r, g, CacheResourceDeployments, ns, name, c.AppsV1().Deployments(ns), nil, func(o *appsv1.Deployment) *corev1.PodTemplateSpec { return &o.Spec.Template }); err == nil {
			if rsList, rErr := topoList[appsv1.ReplicaSet](ctx, r, CacheResourceReplicaSets, ns, false, c.AppsV1().ReplicaSets(ns)); rErr == nil {
				topoAttachReplicaSets(g, rsList, func(rs *appsv1.ReplicaSet) string {
					return cond(isOwnedByCR(rs.OwnerReferences, dep.UID, "", ""), rootID, "")
				}, controllerUIDs)
			}
		}
	case WorkloadKindStatefulSets:
		stsObj, rootID, rootOwners, podTemplate, err = topoLoadRoot(ctx, r, g, CacheResourceStatefulSets, ns, name, c.AppsV1().StatefulSets(ns), controllerUIDs, func(o *appsv1.StatefulSet) *corev1.PodTemplateSpec { return &o.Spec.Template })
	case WorkloadKindDaemonSets:
		_, rootID, rootOwners, podTemplate, err = topoLoadRoot(ctx, r, g, CacheResourceDaemonSets, ns, name, c.AppsV1().DaemonSets(ns), controllerUIDs, func(o *appsv1.DaemonSet) *corev1.PodTemplateSpec { return &o.Spec.Template })
	case WorkloadKindJobs:
		_, rootID, rootOwners, podTemplate, err = topoLoadRoot(ctx, r, g, CacheResourceJobs, ns, name, c.BatchV1().Jobs(ns), controllerUIDs, func(o *batchv1.Job) *corev1.PodTemplateSpec { return &o.Spec.Template })
	case WorkloadKindCronJobs:
		var cj *batchv1.CronJob
		if cj, rootID, rootOwners, podTemplate, err = topoLoadRoot(ctx, r, g, CacheResourceCronJobs, ns, name, c.BatchV1().CronJobs(ns), nil, func(o *batchv1.CronJob) *corev1.PodTemplateSpec { return &o.Spec.JobTemplate.Spec.Template }); err == nil {
			if jobList, jErr := topoList[batchv1.Job](ctx, r, CacheResourceJobs, ns, false, c.BatchV1().Jobs(ns)); jErr == nil {
				owned := slices.DeleteFunc(slices.Clone(jobList), func(j *batchv1.Job) bool { return !isOwnedByCR(j.OwnerReferences, cj.UID, "", "") })
				slices.SortFunc(owned, func(a, b *batchv1.Job) int { return b.CreationTimestamp.Compare(a.CreationTimestamp.Time) })
				for _, job := range owned[:min(len(owned), 5)] {
					jID := g.add("Job", job.Namespace, job.Name, topoJobStatus(job), fmt.Sprintf("Succeeded %d", job.Status.Succeeded), 3)
					g.addEdge(rootID, jID, "manages")
					controllerUIDs[job.UID] = jID
				}
			}
		}
	default:
		return WorkloadTopology{}, fmt.Errorf("unsupported workload kind: %s", kind)
	}
	if err != nil {
		return WorkloadTopology{}, err
	}
	var matchedPods []*corev1.Pod
	if podList, pErr := topoList[corev1.Pod](ctx, r, CacheResourcePods, ns, false, c.CoreV1().Pods(ns)); pErr == nil {
		matchedPods = topoAttachPods(g, podList, controllerUIDs, topoPodStatusWorkload, false, false)
	}
	if stsObj != nil {
		topoAttachStatefulSetPVCs(ctx, r, g, ns, rootID, stsObj)
	}
	topoAttachServicesAndIngresses(ctx, r, dyn, g, ns, rootID, func(sel labels.Selector) bool {
		return (podTemplate != nil && len(podTemplate.Labels) > 0 && sel.Matches(labels.Set(podTemplate.Labels))) || slices.ContainsFunc(matchedPods, func(p *corev1.Pod) bool { return sel.Matches(labels.Set(p.Labels)) })
	})
	if cc == nil || dyn != nil {
		topoAttachWorkloadGovernance(ctx, c, g, ns, kind, name, rootID, podTemplate, matchedPods)
	}
	attachUpstreamOwners(ctx, c, dyn, g, ns, rootID, rootOwners, -1, 4, map[string]bool{rootID: true})
	if podTemplate != nil {
		attachPodSpecDependencies(g, rootID, ns, &podTemplate.Spec)
	}
	return g.build(rootID), nil
}

// GetPodTopology 构建以指定 Pod 为中心的多层资源关系拓扑图。
func GetPodTopology(ctx context.Context, c kubernetes.Interface, ns, name string, dynClients ...dynamic.Interface) (WorkloadTopology, error) {
	return GetPodTopologyWithCache(ctx, c, nil, ns, name, dynClients...)
}
func fetchTopoObj[T any, PT metaObjPtr[T]](ctx context.Context, r *topoReader, g *topologyGraphBuilder, res CacheResource, kind, ns, name string, fallbackLayer int, getter k8sGetter[T]) (string, []metav1.OwnerReference) {
	if obj, err := topoGet(ctx, r, res, ns, name, getter); err == nil {
		return topoAddObj(g, obj), PT(obj).GetOwnerReferences()
	}
	return g.add(kind, ns, name, "neutral", "", fallbackLayer), nil
}
func linkTopoOwner[T any, PT metaObjPtr[T]](ctx context.Context, r *topoReader, c kubernetes.Interface, dyn dynamic.Interface, g *topologyGraphBuilder, res CacheResource, kind, ns, name, childID string, getter k8sGetter[T], visited map[string]bool) {
	id, owners := fetchTopoObj[T, PT](ctx, r, g, res, kind, ns, name, 2, getter)
	g.addEdge(id, childID, "manages")
	visited[id] = true
	attachUpstreamOwners(ctx, c, dyn, g, ns, id, owners, -1, 4, visited)
}

// GetPodTopologyWithCache 优先通过 Per-Cluster Informer 缓存构建 Pod 关系拓扑。
func GetPodTopologyWithCache(ctx context.Context, c kubernetes.Interface, cc *ClusterCache, ns, name string, dynClients ...dynamic.Interface) (WorkloadTopology, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return WorkloadTopology{}, err
	}
	if name = strings.TrimSpace(name); name == "" {
		return WorkloadTopology{}, fmt.Errorf("pod name is required")
	}
	dyn, r := firstDynClient(dynClients), newTopoReader(c, cc)
	r.prewarm(ctx, CacheResourcePods, CacheResourceServices, CacheResourceIngresses)
	pod, err := topoGet(ctx, r, CacheResourcePods, ns, name, c.CoreV1().Pods(ns))
	if err != nil {
		return WorkloadTopology{}, err
	}
	g := newTopoGraph()
	rootID := topoAddPodAndNode(g, pod, topoPodStatusWorkload)
	visited := map[string]bool{rootID: true}
	linkOwners := func(childID string, owners []metav1.OwnerReference, parentKind string, onMatch func(string)) {
		for _, up := range owners {
			if up.Kind == parentKind {
				onMatch(up.Name)
			} else {
				attachUpstreamOwners(ctx, c, dyn, g, ns, childID, []metav1.OwnerReference{up}, 2, 4, visited)
			}
		}
	}
	for _, ref := range pod.OwnerReferences {
		switch ref.Kind {
		case "ReplicaSet":
			rsID, rsOwners := fetchTopoObj[appsv1.ReplicaSet](ctx, r, g, CacheResourceReplicaSets, "ReplicaSet", ns, ref.Name, 3, c.AppsV1().ReplicaSets(ns))
			g.addEdge(rsID, rootID, "manages")
			linkOwners(rsID, rsOwners, "Deployment", func(up string) {
				linkTopoOwner[appsv1.Deployment](ctx, r, c, dyn, g, CacheResourceDeployments, "Deployment", ns, up, rsID, c.AppsV1().Deployments(ns), visited)
			})
		case "Job":
			jID, jobOwners := fetchTopoObj[batchv1.Job](ctx, r, g, CacheResourceJobs, "Job", ns, ref.Name, 2, c.BatchV1().Jobs(ns))
			if len(jobOwners) > 0 {
				n := g.nodeMap[jID]
				n.Layer = 3
				g.nodeMap[jID] = n
			}
			g.addEdge(jID, rootID, "manages")
			linkOwners(jID, jobOwners, "CronJob", func(up string) {
				linkTopoOwner[batchv1.CronJob](ctx, r, c, dyn, g, CacheResourceCronJobs, "CronJob", ns, up, jID, c.BatchV1().CronJobs(ns), visited)
			})
		case "StatefulSet":
			linkTopoOwner[appsv1.StatefulSet](ctx, r, c, dyn, g, CacheResourceStatefulSets, "StatefulSet", ns, ref.Name, rootID, c.AppsV1().StatefulSets(ns), visited)
		case "DaemonSet":
			linkTopoOwner[appsv1.DaemonSet](ctx, r, c, dyn, g, CacheResourceDaemonSets, "DaemonSet", ns, ref.Name, rootID, c.AppsV1().DaemonSets(ns), visited)
		default:
			attachUpstreamOwners(ctx, c, dyn, g, ns, rootID, []metav1.OwnerReference{ref}, 2, 4, visited)
		}
	}
	if len(pod.Labels) > 0 {
		topoAttachServicesAndIngresses(ctx, r, dyn, g, ns, rootID, func(sel labels.Selector) bool { return sel.Matches(labels.Set(pod.Labels)) })
	}
	if cc == nil || dyn != nil {
		topoAttachWorkloadGovernance(ctx, c, g, ns, "", "", rootID, nil, []*corev1.Pod{pod})
	}
	attachPodSpecDependencies(g, rootID, ns, &pod.Spec)
	return g.build(rootID), nil
}

// GetCustomObjectTopology 构建以指定 CRD CustomObject 为中心的多层资源关系拓扑图。
func GetCustomObjectTopology(ctx context.Context, c kubernetes.Interface, dyn dynamic.Interface, crd CRDSummary, ver, ns, name string) (WorkloadTopology, error) {
	return GetCustomObjectTopologyWithCache(ctx, c, nil, dyn, crd, ver, ns, name)
}

// GetCustomObjectTopologyWithCache 优先使用 Per-Cluster Informer 缓存构建 CRD CR 关系拓扑。
func GetCustomObjectTopologyWithCache(ctx context.Context, c kubernetes.Interface, cc *ClusterCache, dyn dynamic.Interface, crd CRDSummary, ver, ns, name string) (WorkloadTopology, error) {
	if name = strings.TrimSpace(name); name == "" {
		return WorkloadTopology{}, fmt.Errorf("custom object name is required")
	}
	cr, err := resolveCRDClient(dyn, crd, ver, ns, false)
	return flatMapErr(cr, err, func(cr crdClient) (WorkloadTopology, error) {
		obj, err := cr.ri.Get(ctx, name, metav1.GetOptions{})
		return mapErr(obj, err, func(obj *uObj) WorkloadTopology {
			g, crKind, crNS, crUID, crName, crStatusRaw := newTopoGraph(), cmp.Or(obj.GetKind(), crd.Kind), obj.GetNamespace(), obj.GetUID(), obj.GetName(), extractCustomObjectStatus(obj)
			rootID := g.addNode(TopologyNode{Kind: crKind, Name: crName, Namespace: crNS, Status: crTopologyStatus(crStatusRaw), Subtitle: cond(crStatusRaw != "", fmt.Sprintf("%s · %s", crStatusRaw, obj.GetAPIVersion()), obj.GetAPIVersion()), Layer: 1, CRDName: crd.Name, CRDVersion: cr.gvr.Version})
			attachUpstreamOwners(ctx, c, dyn, g, crNS, rootID, obj.GetOwnerReferences(), 0, 4, map[string]bool{rootID: true})
			cs, queryNS, r := crNS == "", cond(crNS == "", metav1.NamespaceAll, crNS), newTopoReader(c, cc)
			if cc != nil {
				prewarm := []CacheResource{CacheResourceDeployments, CacheResourceStatefulSets, CacheResourceDaemonSets, CacheResourceCronJobs, CacheResourceReplicaSets, CacheResourceJobs, CacheResourcePods, CacheResourceServices, CacheResourceIngresses, CacheResourcePVCs}
				r.prewarm(ctx, cond(cs, prewarm, append(prewarm, CacheResourceConfigMaps))...)
			}
			var (
				depList []*appsv1.Deployment
				stsList []*appsv1.StatefulSet
				dsList  []*appsv1.DaemonSet
				cjList  []*batchv1.CronJob
				rsList  []*appsv1.ReplicaSet
				jobList []*batchv1.Job
				podList []*corev1.Pod
				svcList []*corev1.Service
				ingList []*networkingv1.Ingress
				cmList  []*corev1.ConfigMap
				secList []*corev1.Secret
				pvcList []*corev1.PersistentVolumeClaim
			)
			tasks := []func(){
				topoTask(ctx, r, CacheResourceDeployments, queryNS, cs, c.AppsV1().Deployments(queryNS), &depList), topoTask(ctx, r, CacheResourceStatefulSets, queryNS, cs, c.AppsV1().StatefulSets(queryNS), &stsList),
				topoTask(ctx, r, CacheResourceDaemonSets, queryNS, cs, c.AppsV1().DaemonSets(queryNS), &dsList), topoTask(ctx, r, CacheResourceCronJobs, queryNS, cs, c.BatchV1().CronJobs(queryNS), &cjList),
				topoTask(ctx, r, CacheResourceReplicaSets, queryNS, cs, c.AppsV1().ReplicaSets(queryNS), &rsList), topoTask(ctx, r, CacheResourceJobs, queryNS, cs, c.BatchV1().Jobs(queryNS), &jobList),
				topoTask(ctx, r, CacheResourcePods, queryNS, cs, c.CoreV1().Pods(queryNS), &podList), topoTask(ctx, r, CacheResourceServices, queryNS, cs, c.CoreV1().Services(queryNS), &svcList),
				topoTask(ctx, r, CacheResourceIngresses, queryNS, cs, c.NetworkingV1().Ingresses(queryNS), &ingList), topoTask(ctx, r, CacheResourcePVCs, queryNS, cs, c.CoreV1().PersistentVolumeClaims(queryNS), &pvcList),
			}
			if !cs {
				tasks = append(tasks, topoTask(ctx, r, CacheResourceConfigMaps, queryNS, false, c.CoreV1().ConfigMaps(queryNS), &cmList), topoTask(ctx, r, "", queryNS, false, c.CoreV1().Secrets(queryNS), &secList))
			}
			runParallel(tasks...)
			ownedByCR := func(refs []metav1.OwnerReference) bool { return isOwnedByCR(refs, crUID, crKind, crName) }
			depUIDs, cjUIDs, podOwnerUIDs := map[types.UID]string{}, map[types.UID]string{}, map[types.UID]string{crUID: rootID}
			addOwnedTopo(g, rootID, depList, ownedByCR, depUIDs)
			addOwnedTopo(g, rootID, stsList, ownedByCR, podOwnerUIDs)
			addOwnedTopo(g, rootID, dsList, ownedByCR, podOwnerUIDs)
			addOwnedTopo(g, rootID, cjList, ownedByCR, cjUIDs)
			topoAttachReplicaSets(g, rsList, func(rs *appsv1.ReplicaSet) string {
				return cond(ownedByCR(rs.OwnerReferences), rootID, findOwnerNodeID(rs.OwnerReferences, depUIDs))
			}, podOwnerUIDs)
			for _, job := range jobList {
				owned := ownedByCR(job.OwnerReferences)
				if parentID := cond(owned, rootID, findOwnerNodeID(job.OwnerReferences, cjUIDs)); parentID != "" {
					jID := g.add("Job", job.Namespace, job.Name, topoJobStatus(job), fmt.Sprintf("Active %d · Succeeded %d", job.Status.Active, job.Status.Succeeded), cond(owned, 2, 3))
					g.addEdge(parentID, jID, "owns")
					podOwnerUIDs[job.UID] = jID
				}
			}
			matchedPods := topoAttachPods(g, podList, podOwnerUIDs, func(p *corev1.Pod, disp string) string {
				return cond(p.Status.Phase == corev1.PodRunning, cond(disp != "Running", "warning", "healthy"), cmp.Or(crdPodTopoStatus[p.Status.Phase], "healthy"))
			}, true, true)
			matchedServices := make(map[string]string)
			for _, svc := range svcList {
				owned, selPodIDs := ownedByCR(svc.OwnerReferences), []string(nil)
				if len(svc.Spec.Selector) > 0 {
					sel := labels.SelectorFromSet(svc.Spec.Selector)
					for _, p := range matchedPods {
						if p.Namespace == svc.Namespace && sel.Matches(labels.Set(p.Labels)) {
							selPodIDs = append(selPodIDs, topoNodeID("Pod", p.Namespace, p.Name))
						}
					}
				}
				if owned || len(selPodIDs) > 0 {
					sID := topoServiceNode(g, svc, 2)
					if owned {
						g.addEdge(rootID, sID, "owns")
					}
					for _, pid := range selPodIDs {
						g.addEdge(sID, pid, "selects")
					}
					matchedServices[svc.Namespace+"/"+svc.Name] = sID
				}
			}
			topoAttachIngresses(g, ingList, matchedServices, func(ns, svcName string) string { return ns + "/" + svcName }, rootID, func(ing *networkingv1.Ingress) bool { return ownedByCR(ing.OwnerReferences) })
			addOwnedTopo(g, rootID, cmList, ownedByCR, nil)
			addOwnedTopo(g, rootID, secList, ownedByCR, nil)
			addOwnedTopo(g, rootID, pvcList, ownedByCR, nil)
			return g.build(rootID)
		})
	})
}
func addOwnedTopo[T metav1.Object](g *topologyGraphBuilder, rootID string, items []T, isOwned func([]metav1.OwnerReference) bool, uidMap map[types.UID]string) {
	for _, item := range items {
		if isOwned(item.GetOwnerReferences()) {
			id := topoAddObj(g, item)
			g.addEdge(rootID, id, "owns")
			if uidMap != nil {
				uidMap[item.GetUID()] = id
			}
		}
	}
}
func isOwnedByCR(refs []metav1.OwnerReference, crUID types.UID, crKind, crName string) bool {
	return slices.ContainsFunc(refs, func(ref metav1.OwnerReference) bool {
		return cond(crUID != "", ref.UID == crUID, ref.Kind == crKind && ref.Name == crName)
	})
}
func findOwnerNodeID(refs []metav1.OwnerReference, ownerMap map[types.UID]string) string {
	for _, ref := range refs {
		if id := ownerMap[ref.UID]; id != "" {
			return id
		}
	}
	return ""
}
func crTopologyStatus(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	has := func(keys ...string) bool {
		return slices.ContainsFunc(keys, func(k string) bool { return strings.Contains(s, k) })
	}
	return cond(s == "", "neutral", cond(has("ready", "running", "active", "bound", "succeeded"), "healthy", cond(has("fail", "error", "unavail", "crash"), "error", "warning")))
}
func attachUpstreamOwners(ctx context.Context, c kubernetes.Interface, dyn dynamic.Interface, g *topologyGraphBuilder, ns, childID string, refs []metav1.OwnerReference, layer, remainingDepth int, visited map[string]bool) {
	if remainingDepth <= 0 {
		return
	}
	for _, ref := range refs {
		ownerKind, ownerName := strings.TrimSpace(ref.Kind), strings.TrimSpace(ref.Name)
		if ownerKind == "" || ownerName == "" {
			continue
		}
		ownerNS, ownerStatus, ownerSub, ownerCRDName, ownerCRDVer := ns, "neutral", strings.TrimSpace(ref.APIVersion), "", ""
		var nextOwners []metav1.OwnerReference
		if dyn != nil && c != nil && ref.APIVersion != "" {
			if gv, err := schema.ParseGroupVersion(ref.APIVersion); err == nil {
				if resList, err := c.Discovery().ServerResourcesForGroupVersion(ref.APIVersion); err == nil && resList != nil {
					if i := slices.IndexFunc(resList.APIResources, func(r metav1.APIResource) bool { return r.Kind == ownerKind && !strings.Contains(r.Name, "/") }); i >= 0 {
						r := resList.APIResources[i]
						gvr := gv.WithResource(r.Name)
						if gvr.Group != "" {
							ownerCRDName, ownerCRDVer = gvr.Resource+"."+gvr.Group, gvr.Version
						}
						var rc dynamic.ResourceInterface = dyn.Resource(gvr)
						if r.Namespaced && ns != "" {
							rc = dyn.Resource(gvr).Namespace(ns)
						} else {
							ownerNS = ""
						}
						if obj, err := rc.Get(ctx, ownerName, metav1.GetOptions{}); err == nil {
							if rawStatus := extractCustomObjectStatus(obj); rawStatus != "" {
								ownerStatus, ownerSub = crTopologyStatus(rawStatus), fmt.Sprintf("%s · %s", rawStatus, ref.APIVersion)
							}
							nextOwners = obj.GetOwnerReferences()
						}
					}
				}
			}
		}
		ownerID := g.addNode(TopologyNode{Kind: ownerKind, Name: ownerName, Namespace: ownerNS, Status: ownerStatus, Subtitle: ownerSub, Layer: layer, CRDName: ownerCRDName, CRDVersion: ownerCRDVer})
		g.addEdge(ownerID, childID, "owns")
		if !visited[ownerID] {
			visited[ownerID] = true
			attachUpstreamOwners(ctx, c, dyn, g, ns, ownerID, nextOwners, min(layer-1, -1), remainingDepth-1, visited)
		}
	}
}
func optName[T any](p *T, fn func(*T) string) string {
	if p == nil {
		return ""
	}
	return fn(p)
}
func attachPodSpecDependencies(g *topologyGraphBuilder, sourceID, ns string, spec *corev1.PodSpec) {
	if spec == nil {
		return
	}
	addDep := func(kind, depName, edgeLabel string) {
		if depName = strings.TrimSpace(depName); depName != "" {
			g.addEdge(sourceID, g.add(kind, ns, depName, "neutral", "", 5), edgeLabel)
		}
	}
	for _, v := range spec.Volumes {
		addDep("ConfigMap", optName(v.ConfigMap, func(x *corev1.ConfigMapVolumeSource) string { return x.Name }), "mounts")
		addDep("Secret", optName(v.Secret, func(x *corev1.SecretVolumeSource) string { return x.SecretName }), "mounts")
		addDep("PVC", optName(v.PersistentVolumeClaim, func(x *corev1.PersistentVolumeClaimVolumeSource) string { return x.ClaimName }), "mounts")
		if v.Projected != nil {
			for _, ps := range v.Projected.Sources {
				addDep("ConfigMap", optName(ps.ConfigMap, func(x *corev1.ConfigMapProjection) string { return x.Name }), "projected")
				addDep("Secret", optName(ps.Secret, func(x *corev1.SecretProjection) string { return x.Name }), "projected")
			}
		}
	}
	for _, ips := range spec.ImagePullSecrets {
		addDep("Secret", ips.Name, "pullSecret")
	}
	for _, c := range slices.Concat(spec.InitContainers, spec.Containers) {
		for _, ef := range c.EnvFrom {
			addDep("ConfigMap", optName(ef.ConfigMapRef, func(x *corev1.ConfigMapEnvSource) string { return x.Name }), "env")
			addDep("Secret", optName(ef.SecretRef, func(x *corev1.SecretEnvSource) string { return x.Name }), "env")
		}
		for _, e := range c.Env {
			if vf := e.ValueFrom; vf != nil {
				addDep("ConfigMap", optName(vf.ConfigMapKeyRef, func(x *corev1.ConfigMapKeySelector) string { return x.Name }), "env")
				addDep("Secret", optName(vf.SecretKeyRef, func(x *corev1.SecretKeySelector) string { return x.Name }), "env")
			}
		}
	}
}
