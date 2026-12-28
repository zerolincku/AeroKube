package kubeclient

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const maxGatewayTopoPodsPerService = 8

type httpRouteRuleGroup struct {
	id          string
	title       string
	subtitle    string
	rules       []HTTPRouteRuleInfo
	backends    []HTTPRouteBackendInfo
	filters     []HTTPRouteFilterInfo
	timeouts    string
	hasRedirect bool
}

func formatWeightLabel(backends []HTTPRouteBackendInfo, target HTTPRouteBackendInfo) string {
	var total int64
	for _, b := range backends {
		if b.Weight > 0 {
			total += b.Weight
		}
	}
	if target.Weight <= 0 {
		return "0%"
	}
	if total <= 0 {
		return cond(target.Port > 0, fmt.Sprintf(":%d", target.Port), "")
	}
	pct := float64(target.Weight) * 100 / float64(total)
	if pct == float64(int64(pct)) {
		return fmt.Sprintf("%d%%", int64(pct))
	}
	return fmt.Sprintf("%.1f%%", pct)
}

func backendSignature(backends []HTTPRouteBackendInfo) string {
	parts := make([]string, 0, len(backends))
	for _, b := range backends {
		parts = append(parts, fmt.Sprintf("%s/%s/%s:%d@%d", cmp.Or(b.Kind, "Service"), b.Namespace, b.Name, b.Port, b.Weight))
	}
	slices.Sort(parts)
	return strings.Join(parts, "|")
}

func filterSignature(filters []HTTPRouteFilterInfo, timeouts string) string {
	parts := make([]string, 0, len(filters)+1)
	for _, f := range filters {
		if f.Type != "" {
			parts = append(parts, f.Type)
		}
	}
	slices.Sort(parts)
	if timeouts != "" {
		parts = append(parts, "timeout:"+timeouts)
	}
	return strings.Join(parts, "|")
}

func groupHTTPRouteRules(rules []HTTPRouteRuleInfo, routeNS, routeName string) []httpRouteRuleGroup {
	order := make([]string, 0)
	byKey := make(map[string]*httpRouteRuleGroup)
	for _, r := range rules {
		key := backendSignature(r.Backends) + "#" + filterSignature(r.FilterItems, r.Timeouts)
		grp, ok := byKey[key]
		if !ok {
			idx := len(order)
			grp = &httpRouteRuleGroup{
				id:       fmt.Sprintf("RouteRule/%s/%s/g%d", routeNS, routeName, idx+1),
				backends: r.Backends,
				filters:  r.FilterItems,
				timeouts: r.Timeouts,
			}
			for _, f := range r.FilterItems {
				if f.Type == "RequestRedirect" {
					grp.hasRedirect = true
				}
			}
			byKey[key] = grp
			order = append(order, key)
		}
		grp.rules = append(grp.rules, r)
	}
	groups := make([]httpRouteRuleGroup, 0, len(order))
	for _, key := range order {
		grp := byKey[key]
		matchCount := 0
		prefixCount, exactCount, regexCount := 0, 0, 0
		firstPath := ""
		for _, r := range grp.rules {
			items := r.MatchItems
			if len(items) == 0 {
				matchCount += len(r.Matches)
				if firstPath == "" && len(r.Matches) > 0 {
					firstPath = r.Matches[0]
				}
				continue
			}
			for _, m := range items {
				matchCount++
				if firstPath == "" {
					firstPath = m.Path
				}
				switch m.PathType {
				case "Exact":
					exactCount++
				case "RegularExpression":
					regexCount++
				default:
					prefixCount++
				}
			}
		}
		typeParts := make([]string, 0, 3)
		if prefixCount > 0 {
			typeParts = append(typeParts, fmt.Sprintf("%d Prefix", prefixCount))
		}
		if exactCount > 0 {
			typeParts = append(typeParts, fmt.Sprintf("%d Exact", exactCount))
		}
		if regexCount > 0 {
			typeParts = append(typeParts, fmt.Sprintf("%d Regex", regexCount))
		}
		title := strings.Join(typeParts, " + ")
		if title == "" {
			title = fmt.Sprintf("%d match", matchCount)
		}
		if len(grp.rules) > 1 {
			title = fmt.Sprintf("%d rules · %s", len(grp.rules), title)
		}
		subParts := make([]string, 0, 3)
		seenFilter := make(map[string]bool)
		for _, f := range grp.filters {
			if f.Type != "" && !seenFilter[f.Type] {
				seenFilter[f.Type] = true
				subParts = append(subParts, f.Type)
			}
		}
		if firstPath != "" {
			subParts = append(subParts, firstPath+cond(matchCount > 1, fmt.Sprintf(" +%d", matchCount-1), ""))
		} else if grp.timeouts != "" {
			subParts = append(subParts, grp.timeouts)
		}
		grp.title = title
		grp.subtitle = strings.Join(subParts, " · ")
		groups = append(groups, *grp)
	}
	return groups
}

func referenceGrantAllows(grants []ReferenceGrantSummary, fromNS, toKind, toName string) (bool, string) {
	for _, g := range grants {
		fromOK := false
		for _, f := range g.From {
			if (f.Group == "" || f.Group == GatewayAPIGroup) &&
				(f.Kind == "" || strings.EqualFold(f.Kind, "HTTPRoute")) &&
				f.Namespace == fromNS {
				fromOK = true
				break
			}
		}
		if !fromOK {
			continue
		}
		for _, to := range g.To {
			groupMatch := to.Group == "" || (strings.EqualFold(toKind, "Service") && to.Group == "core")
			kindMatch := to.Kind == "" || strings.EqualFold(to.Kind, toKind)
			nameMatch := to.Name == "" || to.Name == toName
			if groupMatch && kindMatch && nameMatch {
				return true, g.Name
			}
		}
	}
	return false, ""
}

func listenerEdgeLabel(gw *GatewaySummary, sectionName string) string {
	if sectionName == "" {
		if gw != nil && len(gw.Listeners) > 0 {
			l := gw.Listeners[0]
			if len(gw.Listeners) == 1 {
				return fmt.Sprintf("%s:%d", l.Protocol, l.Port)
			}
			return fmt.Sprintf("%d listeners", len(gw.Listeners))
		}
		return "attaches"
	}
	if gw != nil {
		for _, l := range gw.Listeners {
			if l.Name == sectionName {
				return fmt.Sprintf("%s (%s:%d)", sectionName, l.Protocol, l.Port)
			}
		}
	}
	return sectionName
}

func routeRootSubtitle(hostnames []string, ruleCount int) string {
	hosts := "*"
	if len(hostnames) > 0 {
		hosts = hostnames[0]
		if len(hostnames) > 1 {
			hosts = fmt.Sprintf("%s +%d", hostnames[0], len(hostnames)-1)
		}
	}
	return fmt.Sprintf("%s · %d rules", hosts, ruleCount)
}

func parentRefStatus(p GatewayParentRefInfo, gw *GatewaySummary, gwErr error) (string, string) {
	if gwErr != nil && apierrors.IsNotFound(gwErr) {
		return "error", "Gateway not found"
	}
	sub := ""
	if gw != nil {
		if len(gw.Addresses) > 0 {
			sub = gw.Addresses[0]
		} else if len(gw.Listeners) > 0 {
			sub = fmt.Sprintf("%s:%d", gw.Listeners[0].Protocol, gw.Listeners[0].Port)
		}
	}
	switch {
	case !p.Accepted || !p.ResolvedRefs:
		return cond(!p.ResolvedRefs, "error", "warning"), cmp.Or(p.StatusReason, sub, "Pending")
	case gw != nil && !gw.Programmed:
		return "warning", cmp.Or(sub, "Accepted")
	default:
		return "healthy", cmp.Or(sub, "Programmed")
	}
}

func attachGatewayClassAndParent(
	ctx context.Context, dyn dynamic.Interface, caps GatewayAPICapabilities, g *topologyGraphBuilder,
	gwCache map[string]*GatewaySummary, gwErrCache map[string]error, gcCache map[string]*GatewayClassSummary,
	p GatewayParentRefInfo, childID string,
) {
	if p.Name == "" {
		return
	}
	gwKey := p.Namespace + "/" + p.Name
	gw, loaded := gwCache[gwKey]
	var gwErr error
	if !loaded {
		if caps.GatewayVersion != "" {
			if detail, err := GetGateway(ctx, dyn, caps.GatewayVersion, p.Namespace, p.Name); err == nil {
				cp := detail.GatewaySummary
				gw = &cp
				gwCache[gwKey] = gw
			} else {
				gwErr = err
				gwErrCache[gwKey] = err
				gwCache[gwKey] = nil
			}
		} else {
			gwCache[gwKey] = nil
		}
	} else {
		gwErr = gwErrCache[gwKey]
	}
	st, sub := parentRefStatus(p, gw, gwErr)
	gwID := g.add("Gateway", p.Namespace, p.Name, st, sub, 1)
	g.addEdge(gwID, childID, listenerEdgeLabel(gw, p.SectionName))

	if gw != nil && gw.GatewayClassName != "" {
		gcName := gw.GatewayClassName
		gc, gcLoaded := gcCache[gcName]
		if !gcLoaded && caps.GatewayClassVersion != "" {
			if detail, err := GetGatewayClass(ctx, dyn, caps.GatewayClassVersion, gcName); err == nil {
				cp := detail.GatewayClassSummary
				gc = &cp
				gcCache[gcName] = gc
			} else {
				gcCache[gcName] = nil
			}
		}
		gcStatus, gcSub := "neutral", "GatewayClass"
		if gc != nil {
			gcStatus = cond(gc.Accepted, "healthy", "warning")
			gcSub = cmp.Or(gc.ControllerName, gc.StatusReason, "GatewayClass")
		}
		gcID := g.add("GatewayClass", "", gcName, gcStatus, gcSub, 0)
		g.addEdge(gcID, gwID, "class")
	}
}

func attachServiceDownstream(
	ctx context.Context, c kubernetes.Interface, r *topoReader, g *topologyGraphBuilder,
	svc *corev1.Service, svcID string,
	rsCache map[string]map[string]*appsv1.ReplicaSet, depCache map[string]map[string]*appsv1.Deployment,
) {
	if svc == nil || len(svc.Spec.Selector) == 0 || c == nil {
		return
	}
	var podList []*corev1.Pod
	podList, err := topoList[corev1.Pod, corev1.PodList](ctx, r, CacheResourcePods, svc.Namespace, false, c.CoreV1().Pods(svc.Namespace))
	if err != nil {
		return
	}
	sel := labels.SelectorFromSet(svc.Spec.Selector)
	matched := make([]*corev1.Pod, 0)
	readyCount := 0
	for _, p := range podList {
		if sel.Matches(labels.Set(p.Labels)) {
			matched = append(matched, p)
			if podReady(p) {
				readyCount++
			}
		}
	}
	if existing, ok := g.nodeMap[svcID]; ok {
		if len(matched) == 0 {
			existing.Status = "warning"
			existing.Subtitle = cmp.Or(existing.Subtitle, "") + " · 0 pods"
		} else if readyCount == 0 {
			existing.Status = "error"
			existing.Subtitle = fmt.Sprintf("%s · 0/%d ready", existing.Subtitle, len(matched))
		} else if readyCount < len(matched) {
			existing.Status = "warning"
			existing.Subtitle = fmt.Sprintf("%s · %d/%d ready", existing.Subtitle, readyCount, len(matched))
		} else {
			existing.Status = "healthy"
			existing.Subtitle = fmt.Sprintf("%s · %d/%d ready", existing.Subtitle, readyCount, len(matched))
		}
		g.nodeMap[svcID] = existing
	}
	if len(matched) == 0 {
		return
	}
	if _, ok := rsCache[svc.Namespace]; !ok {
		rsMap := make(map[string]*appsv1.ReplicaSet)
		if rsList, err := topoList[appsv1.ReplicaSet, appsv1.ReplicaSetList](ctx, r, CacheResourceReplicaSets, svc.Namespace, false, c.AppsV1().ReplicaSets(svc.Namespace)); err == nil {
			for _, rs := range rsList {
				rsMap[rs.Name] = rs
			}
		}
		rsCache[svc.Namespace] = rsMap
	}
	if _, ok := depCache[svc.Namespace]; !ok {
		depMap := make(map[string]*appsv1.Deployment)
		if depList, err := topoList[appsv1.Deployment, appsv1.DeploymentList](ctx, r, CacheResourceDeployments, svc.Namespace, false, c.AppsV1().Deployments(svc.Namespace)); err == nil {
			for _, d := range depList {
				depMap[d.Name] = d
			}
		}
		depCache[svc.Namespace] = depMap
	}

	rsMap, depMap := rsCache[svc.Namespace], depCache[svc.Namespace]
	shownPods := 0
	for _, p := range matched {
		if shownPods >= maxGatewayTopoPodsPerService {
			g.truncated = true
			break
		}
		ownerKind, ownerName := "", ""
		for _, ref := range p.OwnerReferences {
			if ref.Controller != nil && *ref.Controller {
				ownerKind, ownerName = ref.Kind, ref.Name
				break
			}
		}
		if ownerKind == "ReplicaSet" {
			if rs, ok := rsMap[ownerName]; ok {
				for _, ref := range rs.OwnerReferences {
					if ref.Controller != nil && *ref.Controller && ref.Kind == "Deployment" {
						ownerKind, ownerName = "Deployment", ref.Name
						break
					}
				}
			}
		}
		disp := computePodDisplayStatus(p)
		pStatus := cmp.Or(workloadPodTopoStatus[strings.ToLower(disp)], "healthy")
		if ownerKind != "" && ownerName != "" && (ownerKind == "Deployment" || ownerKind == "StatefulSet" || ownerKind == "DaemonSet" || ownerKind == "Job") {
			wStatus, wSub := "healthy", ownerKind
			if ownerKind == "Deployment" {
				if d, ok := depMap[ownerName]; ok {
					desired := int32(1)
					if d.Spec.Replicas != nil {
						desired = *d.Spec.Replicas
					}
					wSub = fmt.Sprintf("%d/%d ready", d.Status.ReadyReplicas, desired)
					wStatus = cond(d.Status.ReadyReplicas >= desired, "healthy", cond(d.Status.ReadyReplicas > 0, "warning", "error"))
				}
			}
			wID := g.add(ownerKind, p.Namespace, ownerName, wStatus, wSub, 5)
			g.addEdge(svcID, wID, "routes")
			pID := g.add("Pod", p.Namespace, p.Name, pStatus, disp, 6)
			g.addEdge(wID, pID, "owns")
		} else {
			pID := g.add("Pod", p.Namespace, p.Name, pStatus, disp, 5)
			g.addEdge(svcID, pID, "selects")
		}
		shownPods++
	}
}

func podReady(p *corev1.Pod) bool {
	if p.Status.Phase != corev1.PodRunning {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// GetHTTPRouteTopologyWithCache 构建单条 HTTPRoute 的全链路流量拓扑：
// GatewayClass -> Gateway -> HTTPRoute -> 聚合规则组（及跨命名空间 ReferenceGrant） -> Service -> Workload -> Pod。
func GetHTTPRouteTopologyWithCache(
	ctx context.Context, c kubernetes.Interface, cc *ClusterCache, dyn dynamic.Interface,
	caps GatewayAPICapabilities, ns, name string,
) (WorkloadTopology, error) {
	if caps.HTTPRouteVersion == "" {
		return WorkloadTopology{}, ErrGatewayAPINotInstalled
	}
	detail, err := GetHTTPRoute(ctx, dyn, caps.HTTPRouteVersion, ns, name)
	if err != nil {
		return WorkloadTopology{}, err
	}
	route := detail.HTTPRouteSummary
	g := newTopoGraph()
	r := newTopoReader(c, cc)
	if cc != nil {
		r.prewarm(ctx, CacheResourceServices, CacheResourcePods, CacheResourceReplicaSets, CacheResourceDeployments)
	}

	rootStatus := "healthy"
	if !route.ResolvedRefs {
		rootStatus = "error"
	} else if !route.Accepted {
		rootStatus = "warning"
	}
	rootID := g.add("HTTPRoute", route.Namespace, route.Name, rootStatus, routeRootSubtitle(route.Hostnames, len(route.Rules)), 2)

	gwCache := make(map[string]*GatewaySummary)
	gwErrCache := make(map[string]error)
	gcCache := make(map[string]*GatewayClassSummary)
	for _, p := range route.ParentRefs {
		attachGatewayClassAndParent(ctx, dyn, caps, g, gwCache, gwErrCache, gcCache, p, rootID)
	}

	groups := groupHTTPRouteRules(route.Rules, route.Namespace, route.Name)
	grantCache := make(map[string][]ReferenceGrantSummary)
	svcCache := make(map[string]map[string]*corev1.Service)
	rsCache := make(map[string]map[string]*appsv1.ReplicaSet)
	depCache := make(map[string]map[string]*appsv1.Deployment)
	downstreamDone := make(map[string]bool)

	for _, grp := range groups {
		gStatus := cond(grp.hasRedirect, "neutral", cond(len(grp.backends) == 0, "warning", "healthy"))
		gID := g.addNode(TopologyNode{
			ID:        grp.id,
			Kind:      "RouteRule",
			Name:      grp.title,
			Namespace: route.Namespace,
			Status:    gStatus,
			Subtitle:  grp.subtitle,
			Layer:     3,
		})
		g.addEdge(rootID, gID, cond(grp.hasRedirect, "redirect", "matches"))

		for _, b := range grp.backends {
			bKind := cmp.Or(b.Kind, "Service")
			bNS := cmp.Or(b.Namespace, route.Namespace)
			edgeLabel := formatWeightLabel(grp.backends, b)

			var svcObj *corev1.Service
			bStatus := "healthy"
			bSub := cond(b.Port > 0, fmt.Sprintf(":%d", b.Port), bKind)
			if bKind == "Service" && c != nil {
				if _, ok := svcCache[bNS]; !ok {
					m := make(map[string]*corev1.Service)
					if list, err := topoList[corev1.Service, corev1.ServiceList](ctx, r, CacheResourceServices, bNS, false, c.CoreV1().Services(bNS)); err == nil {
						for _, s := range list {
							m[s.Name] = s
						}
					}
					svcCache[bNS] = m
				}
				if found, ok := svcCache[bNS][b.Name]; ok {
					svcObj = found
					bSub = cmp.Or(string(found.Spec.Type), "Service") + cond(b.Port > 0, fmt.Sprintf(" :%d", b.Port), "")
				} else {
					bStatus = "error"
					bSub = "Service not found"
				}
			}

			grantStatus, grantOK, grantName := "", true, ""
			if bNS != route.Namespace && b.Name != "" {
				if _, loaded := grantCache[bNS]; !loaded && caps.ReferenceGrantVersion != "" {
					if list, err := ListReferenceGrants(ctx, dyn, caps.ReferenceGrantVersion, bNS); err == nil {
						grantCache[bNS] = list
					} else {
						grantCache[bNS] = nil
					}
				}
				grantOK, grantName = referenceGrantAllows(grantCache[bNS], route.Namespace, bKind, b.Name)
				grantStatus = cond(grantOK, "healthy", "error")
				if !grantOK {
					bStatus = "error"
				}
			}

			bID := g.add(bKind, bNS, b.Name, bStatus, bSub, 4)
			if grantStatus != "" {
				rgName := cmp.Or(grantName, "missing-grant-"+bNS)
				rgSub := cond(grantOK, fmt.Sprintf("allows %s → %s", route.Namespace, bNS), "Missing ReferenceGrant")
				rgID := g.add("ReferenceGrant", bNS, rgName, grantStatus, rgSub, 3)
				g.addEdge(rootID, rgID, "cross-ns")
				g.addEdge(rgID, bID, cond(grantOK, "allows", "denied"))
			}
			g.addEdge(gID, bID, edgeLabel)

			if bKind == "Service" && svcObj != nil && !downstreamDone[bID] {
				downstreamDone[bID] = true
				attachServiceDownstream(ctx, c, r, g, svcObj, bID, rsCache, depCache)
			}
		}
	}
	return g.build(rootID), nil
}

// GetGatewayAPITopologyWithCache 构建集群/命名空间级别的 Gateway API 流量拓扑：
// GatewayClass -> Gateway -> HTTPRoute/GRPCRoute/TCPRoute/TLSRoute -> Backend Service。
func GetGatewayAPITopologyWithCache(
	ctx context.Context, c kubernetes.Interface, cc *ClusterCache, dyn dynamic.Interface,
	caps GatewayAPICapabilities, ns string,
) (WorkloadTopology, error) {
	g := newTopoGraph()
	r := newTopoReader(c, cc)
	if cc != nil {
		r.prewarm(ctx, CacheResourceServices)
	}

	gcMap := make(map[string]GatewayClassSummary)
	if caps.GatewayClassVersion != "" {
		if list, err := ListGatewayClasses(ctx, dyn, caps.GatewayClassVersion); err == nil {
			for _, gc := range list {
				gcMap[gc.Name] = gc
			}
		}
	}

	gwMap := make(map[string]GatewaySummary)
	if caps.GatewayVersion != "" {
		if list, err := ListGateways(ctx, dyn, caps.GatewayVersion, ns); err == nil {
			for _, gw := range list {
				gwMap[gw.Namespace+"/"+gw.Name] = gw
				gwStatus := cond(gw.Programmed, "healthy", cond(gw.Accepted, "warning", "error"))
				gwSub := cond(len(gw.Addresses) > 0, gw.Addresses[0], fmt.Sprintf("%d routes", gw.AttachedRoutes))
				gwID := g.add("Gateway", gw.Namespace, gw.Name, gwStatus, gwSub, 1)
				if gw.GatewayClassName != "" {
					gc, hasGC := gcMap[gw.GatewayClassName]
					gcStatus := cond(hasGC && gc.Accepted, "healthy", cond(hasGC, "warning", "neutral"))
					gcSub := cond(hasGC, cmp.Or(gc.ControllerName, "GatewayClass"), "GatewayClass")
					gcID := g.add("GatewayClass", "", gw.GatewayClassName, gcStatus, gcSub, 0)
					g.addEdge(gcID, gwID, "class")
				}
			}
		}
	}

	// 预加载可见范围内的 Service 存在性索引。
	svcExists := make(map[string]*corev1.Service)
	allNS := ns == "" || ns == "_all"
	if c != nil {
		targetNS := cond(allNS, metav1.NamespaceAll, ns)
		if list, err := topoList[corev1.Service, corev1.ServiceList](ctx, r, CacheResourceServices, targetNS, allNS, c.CoreV1().Services(targetNS)); err == nil {
			for _, s := range list {
				svcExists[s.Namespace+"/"+s.Name] = s
			}
		}
	}

	gwCache := make(map[string]*GatewaySummary)
	gwErrCache := make(map[string]error)
	gcCache := make(map[string]*GatewayClassSummary)
	for k, v := range gwMap {
		cp := v
		gwCache[k] = &cp
	}
	for k, v := range gcMap {
		cp := v
		gcCache[k] = &cp
	}

	addRouteBackends := func(routeID, routeNS string, backends []HTTPRouteBackendInfo, label string) {
		for _, b := range backends {
			if b.Name == "" {
				continue
			}
			bKind := cmp.Or(b.Kind, "Service")
			bNS := cmp.Or(b.Namespace, routeNS)
			bStatus, bSub := "healthy", cond(b.Port > 0, fmt.Sprintf(":%d", b.Port), bKind)
			if bKind == "Service" && c != nil {
				if svc, ok := svcExists[bNS+"/"+b.Name]; ok {
					bSub = cmp.Or(string(svc.Spec.Type), "Service") + cond(b.Port > 0, fmt.Sprintf(" :%d", b.Port), "")
				} else if allNS || bNS == ns {
					bStatus = "error"
					bSub = "Service not found"
				}
			}
			bID := g.add(bKind, bNS, b.Name, bStatus, bSub, 3)
			g.addEdge(routeID, bID, label)
		}
	}

	if caps.HTTPRouteVersion != "" {
		if routes, err := ListHTTPRoutes(ctx, dyn, caps.HTTPRouteVersion, ns); err == nil {
			for _, hr := range routes {
				rStatus := cond(!hr.ResolvedRefs, "error", cond(!hr.Accepted, "warning", "healthy"))
				rID := g.add("HTTPRoute", hr.Namespace, hr.Name, rStatus, routeRootSubtitle(hr.Hostnames, len(hr.Rules)), 2)
				for _, p := range hr.ParentRefs {
					attachGatewayClassAndParent(ctx, dyn, caps, g, gwCache, gwErrCache, gcCache, p, rID)
				}
				seen := make(map[string]int)
				for _, rule := range hr.Rules {
					for _, b := range rule.Backends {
						if b.Name != "" {
							seen[cmp.Or(b.Kind, "Service")+"/"+cmp.Or(b.Namespace, hr.Namespace)+"/"+b.Name]++
						}
					}
				}
				added := make(map[string]bool)
				for _, rule := range hr.Rules {
					for _, b := range rule.Backends {
						key := cmp.Or(b.Kind, "Service") + "/" + cmp.Or(b.Namespace, hr.Namespace) + "/" + b.Name
						if b.Name == "" || added[key] {
							continue
						}
						added[key] = true
						cnt := seen[key]
						lbl := cond(cnt > 1, fmt.Sprintf("%d rules", cnt), formatWeightLabel(rule.Backends, b))
						addRouteBackends(rID, hr.Namespace, []HTTPRouteBackendInfo{b}, lbl)
					}
				}
			}
		}
	}

	if caps.GRPCRouteVersion != "" {
		if routes, err := ListGRPCRoutes(ctx, dyn, caps.GRPCRouteVersion, ns); err == nil {
			for _, gr := range routes {
				rStatus := cond(!gr.ResolvedRefs, "error", cond(!gr.Accepted, "warning", "healthy"))
				rID := g.add("GRPCRoute", gr.Namespace, gr.Name, rStatus, routeRootSubtitle(gr.Hostnames, len(gr.Rules)), 2)
				for _, p := range gr.ParentRefs {
					attachGatewayClassAndParent(ctx, dyn, caps, g, gwCache, gwErrCache, gcCache, p, rID)
				}
				for _, rule := range gr.Rules {
					addRouteBackends(rID, gr.Namespace, rule.Backends, "grpc")
				}
			}
		}
	}
	if caps.TCPRouteVersion != "" {
		if routes, err := ListTCPRoutes(ctx, dyn, caps.TCPRouteVersion, ns); err == nil {
			for _, tr := range routes {
				rStatus := cond(!tr.ResolvedRefs, "error", cond(!tr.Accepted, "warning", "healthy"))
				rID := g.add("TCPRoute", tr.Namespace, tr.Name, rStatus, fmt.Sprintf("%d backends", len(tr.Backends)), 2)
				for _, p := range tr.ParentRefs {
					attachGatewayClassAndParent(ctx, dyn, caps, g, gwCache, gwErrCache, gcCache, p, rID)
				}
				addRouteBackends(rID, tr.Namespace, tr.Backends, "tcp")
			}
		}
	}
	if caps.TLSRouteVersion != "" {
		if routes, err := ListTLSRoutes(ctx, dyn, caps.TLSRouteVersion, ns); err == nil {
			for _, tlr := range routes {
				rStatus := cond(!tlr.ResolvedRefs, "error", cond(!tlr.Accepted, "warning", "healthy"))
				rID := g.add("TLSRoute", tlr.Namespace, tlr.Name, rStatus, routeRootSubtitle(tlr.Hostnames, len(tlr.Backends)), 2)
				for _, p := range tlr.ParentRefs {
					attachGatewayClassAndParent(ctx, dyn, caps, g, gwCache, gwErrCache, gcCache, p, rID)
				}
				addRouteBackends(rID, tlr.Namespace, tlr.Backends, "tls")
			}
		}
	}

	return g.build(""), nil
}
