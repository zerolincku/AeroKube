package kubeclient

import (
	"context"
	"fmt"
	"strings"
	"sync"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	maxCRDTopoClusterScopedListLimit int64 = 500
	maxCRDTopoPods                   int   = 20
)

// GetCustomObjectTopology 构建以指定 CRD CustomObject 为中心的多层资源关系拓扑图。
// 通过 OwnerReference 链路自动发现 CR 下属的 Deployment/StatefulSet/DaemonSet/Job/CronJob、
// Service/Ingress、ReplicaSet、Pod 及其挂载的 ConfigMap/Secret/PVC/Node 依赖。
func GetCustomObjectTopology(
	ctx context.Context,
	client kubernetes.Interface,
	dynClient dynamic.Interface,
	crd CRDSummary,
	version string,
	namespace string,
	name string,
) (WorkloadTopology, error) {
	return GetCustomObjectTopologyWithCache(ctx, client, nil, dynClient, crd, version, namespace, name)
}

// GetCustomObjectTopologyWithCache 优先使用 Per-Cluster Informer 缓存构建 CRD CR 关系拓扑；
// 未命中缓存的集群级查询会通过 Continue 令牌分页拉取（上限 10000 条），避免 500 条截断丢失关系边。
func GetCustomObjectTopologyWithCache(
	ctx context.Context,
	client kubernetes.Interface,
	clusterCache *ClusterCache,
	dynClient dynamic.Interface,
	crd CRDSummary,
	version string,
	namespace string,
	name string,
) (WorkloadTopology, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return WorkloadTopology{}, fmt.Errorf("custom object name is required")
	}
	gvr, err := resolveCRDGVR(crd, version)
	if err != nil {
		return WorkloadTopology{}, err
	}
	ri, err := dynamicResourceForObject(dynClient, gvr, crd.Scope, namespace)
	if err != nil {
		return WorkloadTopology{}, err
	}
	obj, err := ri.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return WorkloadTopology{}, err
	}

	g := newTopologyGraphBuilder()
	crKind := obj.GetKind()
	if crKind == "" {
		crKind = crd.Kind
	}
	crNS := obj.GetNamespace()
	crUID := obj.GetUID()
	crStatusRaw := extractCustomObjectStatus(obj)
	rootID := topoNodeID(crKind, crNS, obj.GetName())

	subtitle := obj.GetAPIVersion()
	if crStatusRaw != "" {
		subtitle = fmt.Sprintf("%s · %s", crStatusRaw, obj.GetAPIVersion())
	}
	g.addNode(TopologyNode{
		ID:         rootID,
		Kind:       crKind,
		Name:       obj.GetName(),
		Namespace:  crNS,
		Status:     crTopologyStatus(crStatusRaw),
		Subtitle:   subtitle,
		Layer:      1,
		CRDName:    crd.Name,
		CRDVersion: gvr.Version,
	})

	// 上游 OwnerReference（如果该 CR 本身由更上层资源托管）
	if owners := obj.GetOwnerReferences(); len(owners) > 0 {
		attachUpstreamOwners(ctx, client, dynClient, g, crNS, rootID, owners, 0, 4, map[string]bool{rootID: true})
	}

	isClusterScoped := crNS == ""
	queryNS := crNS
	if isClusterScoped {
		queryNS = metav1.NamespaceAll
	}

	reader := newTopoReader(client, clusterCache)
	if clusterCache != nil {
		prewarmResources := []CacheResource{
			CacheResourceDeployments,
			CacheResourceStatefulSets,
			CacheResourceDaemonSets,
			CacheResourceCronJobs,
			CacheResourceReplicaSets,
			CacheResourceJobs,
			CacheResourcePods,
			CacheResourceServices,
			CacheResourceIngresses,
			CacheResourcePVCs,
		}
		if !isClusterScoped {
			prewarmResources = append(prewarmResources, CacheResourceConfigMaps)
		}
		reader.prewarm(ctx, prewarmResources...)
	}

	// 并发拉取各层关联资源（集群级 CR 严禁全集群拉取 ConfigMaps/Secrets，避免大集群 OOM 与敏感信息泛读）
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
		wg      sync.WaitGroup
	)
	wg.Add(10)
	go func() { defer wg.Done(); depList, _ = reader.listDeployments(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); stsList, _ = reader.listStatefulSets(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); dsList, _ = reader.listDaemonSets(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); cjList, _ = reader.listCronJobs(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); rsList, _ = reader.listReplicaSets(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); jobList, _ = reader.listJobs(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); podList, _ = reader.listPods(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); svcList, _ = reader.listServices(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); ingList, _ = reader.listIngresses(ctx, queryNS, isClusterScoped) }()
	go func() { defer wg.Done(); pvcList, _ = reader.listPVCs(ctx, queryNS, isClusterScoped) }()
	if !isClusterScoped {
		wg.Add(2)
		go func() { defer wg.Done(); cmList, _ = reader.listConfigMaps(ctx, queryNS, false) }()
		go func() { defer wg.Done(); secList, _ = reader.listSecrets(ctx, queryNS, false) }()
	}
	wg.Wait()

	deploymentUIDs := make(map[types.UID]string)
	cronJobUIDs := make(map[types.UID]string)
	podOwnerUIDs := make(map[types.UID]string)
	podOwnerUIDs[crUID] = rootID

	// Layer 2: Owned Deployments / StatefulSets / DaemonSets / Jobs / CronJobs
	for _, dep := range depList {
		if !isOwnedByCR(dep.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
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
		id := topoNodeID("Deployment", dep.Namespace, dep.Name)
		g.addNode(TopologyNode{
			ID:        id,
			Kind:      "Deployment",
			Name:      dep.Name,
			Namespace: dep.Namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("%d/%d Ready", dep.Status.ReadyReplicas, desired),
			Layer:     2,
		})
		g.addEdge(rootID, id, "owns")
		deploymentUIDs[dep.UID] = id
	}

	for _, sts := range stsList {
		if !isOwnedByCR(sts.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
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
		id := topoNodeID("StatefulSet", sts.Namespace, sts.Name)
		g.addNode(TopologyNode{
			ID:        id,
			Kind:      "StatefulSet",
			Name:      sts.Name,
			Namespace: sts.Namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("%d/%d Ready", sts.Status.ReadyReplicas, desired),
			Layer:     2,
		})
		g.addEdge(rootID, id, "owns")
		podOwnerUIDs[sts.UID] = id
	}

	for _, ds := range dsList {
		if !isOwnedByCR(ds.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
		}
		status := "healthy"
		if ds.Status.NumberReady < ds.Status.DesiredNumberScheduled {
			status = "warning"
		}
		id := topoNodeID("DaemonSet", ds.Namespace, ds.Name)
		g.addNode(TopologyNode{
			ID:        id,
			Kind:      "DaemonSet",
			Name:      ds.Name,
			Namespace: ds.Namespace,
			Status:    status,
			Subtitle:  fmt.Sprintf("%d/%d Ready", ds.Status.NumberReady, ds.Status.DesiredNumberScheduled),
			Layer:     2,
		})
		g.addEdge(rootID, id, "owns")
		podOwnerUIDs[ds.UID] = id
	}

	for _, cj := range cjList {
		if !isOwnedByCR(cj.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
		}
		status := "healthy"
		if cj.Spec.Suspend != nil && *cj.Spec.Suspend {
			status = "neutral"
		}
		id := topoNodeID("CronJob", cj.Namespace, cj.Name)
		g.addNode(TopologyNode{
			ID:        id,
			Kind:      "CronJob",
			Name:      cj.Name,
			Namespace: cj.Namespace,
			Status:    status,
			Subtitle:  cj.Spec.Schedule,
			Layer:     2,
		})
		g.addEdge(rootID, id, "owns")
		cronJobUIDs[cj.UID] = id
	}

	// Layer 3: Owned ReplicaSets & Jobs
	for _, rs := range rsList {
		parentID := ""
		if isOwnedByCR(rs.OwnerReferences, crUID, crKind, obj.GetName()) {
			parentID = rootID
		} else {
			for _, ref := range rs.OwnerReferences {
				if depID, ok := deploymentUIDs[ref.UID]; ok {
					parentID = depID
					break
				}
			}
		}
		if parentID == "" {
			continue
		}
		desired := int32(0)
		if rs.Spec.Replicas != nil {
			desired = *rs.Spec.Replicas
		}
		if desired == 0 && rs.Status.Replicas == 0 {
			continue
		}
		rsStatus := "healthy"
		if rs.Status.ReadyReplicas < desired {
			rsStatus = "warning"
		}
		rsID := topoNodeID("ReplicaSet", rs.Namespace, rs.Name)
		g.addNode(TopologyNode{
			ID:        rsID,
			Kind:      "ReplicaSet",
			Name:      rs.Name,
			Namespace: rs.Namespace,
			Status:    rsStatus,
			Subtitle:  fmt.Sprintf("%d/%d Ready", rs.Status.ReadyReplicas, desired),
			Layer:     3,
		})
		g.addEdge(parentID, rsID, "manages")
		podOwnerUIDs[rs.UID] = rsID
	}

	for _, job := range jobList {
		parentID := ""
		layer := 3
		if isOwnedByCR(job.OwnerReferences, crUID, crKind, obj.GetName()) {
			parentID = rootID
			layer = 2
		} else {
			for _, ref := range job.OwnerReferences {
				if cjID, ok := cronJobUIDs[ref.UID]; ok {
					parentID = cjID
					break
				}
			}
		}
		if parentID == "" {
			continue
		}
		jStatus := "healthy"
		if job.Status.Failed > 0 && job.Status.Succeeded == 0 {
			jStatus = "error"
		} else if job.Status.Active > 0 {
			jStatus = "warning"
		}
		jID := topoNodeID("Job", job.Namespace, job.Name)
		g.addNode(TopologyNode{
			ID:        jID,
			Kind:      "Job",
			Name:      job.Name,
			Namespace: job.Namespace,
			Status:    jStatus,
			Subtitle:  fmt.Sprintf("Active %d · Succeeded %d", job.Status.Active, job.Status.Succeeded),
			Layer:     layer,
		})
		g.addEdge(parentID, jID, "owns")
		podOwnerUIDs[job.UID] = jID
	}

	// Layer 4: Pods + Layer 5: Node & Pod Dependencies（最多渲染 20 个 Pod 避免拓扑图膨胀）
	matchedPods := make([]*corev1.Pod, 0)
	for _, pod := range podList {
		if len(matchedPods) >= maxCRDTopoPods {
			break
		}
		ownerNodeID := ""
		for _, ref := range pod.OwnerReferences {
			if id, ok := podOwnerUIDs[ref.UID]; ok {
				ownerNodeID = id
				break
			}
		}
		if ownerNodeID == "" {
			continue
		}
		matchedPods = append(matchedPods, pod)
		pID := topoNodeID("Pod", pod.Namespace, pod.Name)
		displayStatus := computePodDisplayStatus(pod)
		pStatus := "healthy"
		switch pod.Status.Phase {
		case corev1.PodFailed:
			pStatus = "error"
		case corev1.PodPending:
			pStatus = "warning"
		case corev1.PodRunning:
			if displayStatus != "Running" {
				pStatus = "warning"
			}
		case corev1.PodSucceeded:
			pStatus = "neutral"
		}
		pSubtitle := displayStatus
		if pod.Status.PodIP != "" {
			pSubtitle = fmt.Sprintf("%s · %s", displayStatus, pod.Status.PodIP)
		}
		g.addNode(TopologyNode{
			ID:        pID,
			Kind:      "Pod",
			Name:      pod.Name,
			Namespace: pod.Namespace,
			Status:    pStatus,
			Subtitle:  pSubtitle,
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
		attachPodSpecDependencies(g, pID, pod.Namespace, &pod.Spec)
	}

	// Services（CR 直接拥有，或 Selector 匹配到 CR 旗下 Pod）
	matchedServices := make(map[string]string) // ns/name -> nodeID
	for _, svc := range svcList {
		owned := isOwnedByCR(svc.OwnerReferences, crUID, crKind, obj.GetName())
		selectedPodIDs := make([]string, 0)
		if len(svc.Spec.Selector) > 0 {
			sel := labels.SelectorFromSet(svc.Spec.Selector)
			for _, pod := range matchedPods {
				if pod.Namespace == svc.Namespace && sel.Matches(labels.Set(pod.Labels)) {
					selectedPodIDs = append(selectedPodIDs, topoNodeID("Pod", pod.Namespace, pod.Name))
				}
			}
		}
		if !owned && len(selectedPodIDs) == 0 {
			continue
		}
		sID := topoNodeID("Service", svc.Namespace, svc.Name)
		subtitle := string(svc.Spec.Type)
		if svc.Spec.ClusterIP != "" && svc.Spec.ClusterIP != "None" {
			subtitle = fmt.Sprintf("%s · %s", svc.Spec.Type, svc.Spec.ClusterIP)
		}
		g.addNode(TopologyNode{
			ID:        sID,
			Kind:      "Service",
			Name:      svc.Name,
			Namespace: svc.Namespace,
			Status:    "healthy",
			Subtitle:  subtitle,
			Layer:     2,
		})
		if owned {
			g.addEdge(rootID, sID, "owns")
		}
		for _, selectedPodID := range selectedPodIDs {
			g.addEdge(sID, selectedPodID, "selects")
		}
		matchedServices[svc.Namespace+"/"+svc.Name] = sID
	}

	// Ingresses（CR 直接拥有，或路由指向已匹配的 Service）
	for _, ing := range ingList {
		owned := isOwnedByCR(ing.OwnerReferences, crUID, crKind, obj.GetName())
		linkedSvcs := make(map[string]struct{})
		if ing.Spec.DefaultBackend != nil && ing.Spec.DefaultBackend.Service != nil {
			key := ing.Namespace + "/" + ing.Spec.DefaultBackend.Service.Name
			if _, ok := matchedServices[key]; ok {
				linkedSvcs[key] = struct{}{}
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
					key := ing.Namespace + "/" + path.Backend.Service.Name
					if _, ok := matchedServices[key]; ok {
						linkedSvcs[key] = struct{}{}
					}
				}
			}
		}
		if !owned && len(linkedSvcs) == 0 {
			continue
		}
		ingID := topoNodeID("Ingress", ing.Namespace, ing.Name)
		g.addNode(TopologyNode{
			ID:        ingID,
			Kind:      "Ingress",
			Name:      ing.Name,
			Namespace: ing.Namespace,
			Status:    "healthy",
			Subtitle:  strings.Join(hosts, ", "),
			Layer:     0,
		})
		if owned && len(linkedSvcs) == 0 {
			g.addEdge(ingID, rootID, "routes")
		}
		for key := range linkedSvcs {
			g.addEdge(ingID, matchedServices[key], "routes")
		}
	}

	// 直接由 CR 拥有的 ConfigMap / Secret / PVC（集群级 CR 仅扫描 PVC，不进行全集群 ConfigMap/Secret 拉取）
	for _, cm := range cmList {
		if !isOwnedByCR(cm.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
		}
		id := topoNodeID("ConfigMap", cm.Namespace, cm.Name)
		g.addNode(TopologyNode{ID: id, Kind: "ConfigMap", Name: cm.Name, Namespace: cm.Namespace, Status: "neutral", Layer: 5})
		g.addEdge(rootID, id, "owns")
	}
	for _, sec := range secList {
		if !isOwnedByCR(sec.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
		}
		id := topoNodeID("Secret", sec.Namespace, sec.Name)
		g.addNode(TopologyNode{ID: id, Kind: "Secret", Name: sec.Name, Namespace: sec.Namespace, Status: "neutral", Layer: 5})
		g.addEdge(rootID, id, "owns")
	}
	for _, pvc := range pvcList {
		if !isOwnedByCR(pvc.OwnerReferences, crUID, crKind, obj.GetName()) {
			continue
		}
		id := topoNodeID("PVC", pvc.Namespace, pvc.Name)
		g.addNode(TopologyNode{ID: id, Kind: "PVC", Name: pvc.Name, Namespace: pvc.Namespace, Status: "neutral", Layer: 5})
		g.addEdge(rootID, id, "owns")
	}

	return g.build(rootID), nil
}

func isOwnedByCR(refs []metav1.OwnerReference, crUID types.UID, crKind, crName string) bool {
	for _, ref := range refs {
		if crUID != "" {
			if ref.UID == crUID {
				return true
			}
			continue
		}
		if ref.Kind == crKind && ref.Name == crName {
			return true
		}
	}
	return false
}

func crTopologyStatus(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return "neutral"
	case strings.Contains(s, "ready") || strings.Contains(s, "running") || strings.Contains(s, "active") || strings.Contains(s, "bound") || strings.Contains(s, "succeeded"):
		return "healthy"
	case strings.Contains(s, "fail") || strings.Contains(s, "error") || strings.Contains(s, "unavail") || strings.Contains(s, "crash"):
		return "error"
	default:
		return "warning"
	}
}
