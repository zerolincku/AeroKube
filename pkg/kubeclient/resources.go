package kubeclient

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

const secretRedactedValue = "***REDACTED***"

// ServicePortItem 描述 Service 暴露的端口映射规则。
type ServicePortItem struct {
	Name       string `json:"name,omitempty"`
	Protocol   string `json:"protocol"`
	Port       int32  `json:"port"`
	TargetPort string `json:"target_port"`
	NodePort   int32  `json:"node_port,omitempty"`
}

// ServiceEndpointAddress 描述 Service 后端关联 Pod IP 与所在节点。
type ServiceEndpointAddress struct {
	IP       string `json:"ip"`
	NodeName string `json:"node_name,omitempty"`
	PodName  string `json:"pod_name,omitempty"`
	Ready    bool   `json:"ready"`
}

// ServiceSummary 表示 Service 列表项。
type ServiceSummary struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Type        string            `json:"type"`
	ClusterIP   string            `json:"cluster_ip"`
	ExternalIPs []string          `json:"external_ips"`
	Ports       []ServicePortItem `json:"ports"`
	Selector    map[string]string `json:"selector"`
	Labels      map[string]string `json:"labels"`
	CreatedAt   time.Time         `json:"created_at"`
}

// ServiceDetail 表示 Service 详情，含 Endpoints 就绪后端列表和干净 YAML。
type ServiceDetail struct {
	ServiceSummary
	SessionAffinity string                   `json:"session_affinity"`
	Annotations     map[string]string        `json:"annotations"`
	Endpoints       []ServiceEndpointAddress `json:"endpoints"`
	YAML            string                   `json:"yaml"`
}

// ConfigMapSummary 表示 ConfigMap 列表项。
type ConfigMapSummary struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace"`
	Keys       []string          `json:"keys"`
	BinaryKeys []string          `json:"binary_keys"`
	DataCount  int               `json:"data_count"`
	Immutable  bool              `json:"immutable"`
	Labels     map[string]string `json:"labels"`
	CreatedAt  time.Time         `json:"created_at"`
}

// ConfigMapDetail 表示 ConfigMap 完整键值对详情与 YAML。
type ConfigMapDetail struct {
	ConfigMapSummary
	Annotations map[string]string `json:"annotations"`
	Data        map[string]string `json:"data"`
	YAML        string            `json:"yaml"`
}

// SecretSummary 表示默认脱敏的 Secret 列表项（不返回任何明文）。
type SecretSummary struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Type      string            `json:"type"`
	Keys      []string          `json:"keys"`
	DataCount int               `json:"data_count"`
	Immutable bool              `json:"immutable"`
	Labels    map[string]string `json:"labels"`
	CreatedAt time.Time         `json:"created_at"`
}

// SecretDetail 表示默认脱敏的 Secret 详情（YAML 中的 data/stringData 全部打码）。
type SecretDetail struct {
	SecretSummary
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// SecretRevealEntry 表示按需解密查看的单条 Secret 键值。
type SecretRevealEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Binary bool   `json:"binary"`
}

// SecretRevealResult 表示按需揭示后的 Secret 明文条目列表。
type SecretRevealResult struct {
	Name      string              `json:"name"`
	Namespace string              `json:"namespace"`
	Type      string              `json:"type"`
	Entries   []SecretRevealEntry `json:"entries"`
}

// ListServices 查询命名空间（或全部命名空间 _all）下的 Service 列表。
func ListServices(ctx context.Context, client kubernetes.Interface, namespace string) ([]ServiceSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	list, err := client.CoreV1().Services(targetNS).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]ServiceSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toServiceSummary(&list.Items[i]))
	}
	slices.SortFunc(items, func(a, b ServiceSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// GetService 获取单个 Service 详情、关联 Endpoints 后端地址与干净 YAML。
func GetService(ctx context.Context, client kubernetes.Interface, namespace, name string) (ServiceDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return ServiceDetail{}, err
	}
	name = strings.TrimSpace(name)
	svc, err := client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return ServiceDetail{}, err
	}

	endpoints := make([]ServiceEndpointAddress, 0)
	sel := labels.Set{"kubernetes.io/service-name": name}.AsSelector().String()
	esList, esErr := client.DiscoveryV1().EndpointSlices(namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if esErr == nil && esList != nil {
		seen := make(map[string]struct{})
		for i := range esList.Items {
			for _, epEntry := range esList.Items[i].Endpoints {
				ready := epEntry.Conditions.Ready == nil || *epEntry.Conditions.Ready
				var nodeName, podName string
				if epEntry.NodeName != nil {
					nodeName = *epEntry.NodeName
				}
				if epEntry.TargetRef != nil && epEntry.TargetRef.Kind == "Pod" {
					podName = epEntry.TargetRef.Name
				}
				for _, addr := range epEntry.Addresses {
					key := fmt.Sprintf("%s|%t", addr, ready)
					if _, dup := seen[key]; dup {
						continue
					}
					seen[key] = struct{}{}
					endpoints = append(endpoints, ServiceEndpointAddress{
						IP:       addr,
						NodeName: nodeName,
						PodName:  podName,
						Ready:    ready,
					})
				}
			}
		}
	} else if esErr != nil && !apierrors.IsNotFound(esErr) && !apierrors.IsForbidden(esErr) && !apierrors.IsMethodNotSupported(esErr) {
		return ServiceDetail{}, esErr
	}

	if len(endpoints) == 0 {
		ep, epErr := client.CoreV1().Endpoints(namespace).Get(ctx, name, metav1.GetOptions{})
		if epErr == nil && ep != nil {
			for _, subset := range ep.Subsets {
				for _, addr := range subset.Addresses {
					endpoints = append(endpoints, endpointAddress(addr, true))
				}
				for _, addr := range subset.NotReadyAddresses {
					endpoints = append(endpoints, endpointAddress(addr, false))
				}
			}
		} else if epErr != nil && !apierrors.IsNotFound(epErr) && !apierrors.IsForbidden(epErr) {
			return ServiceDetail{}, epErr
		}
	}

	clean := svc.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Service"}
	clean.ManagedFields = nil
	rawYAML, err := yaml.Marshal(clean)
	if err != nil {
		return ServiceDetail{}, fmt.Errorf("marshal service yaml: %w", err)
	}

	return ServiceDetail{
		ServiceSummary:  toServiceSummary(svc),
		SessionAffinity: string(svc.Spec.SessionAffinity),
		Annotations:     copyStringMap(svc.Annotations),
		Endpoints:       endpoints,
		YAML:            string(rawYAML),
	}, nil
}

// ListConfigMaps 查询命名空间（或全部命名空间 _all）下的 ConfigMap 列表。
func ListConfigMaps(ctx context.Context, client kubernetes.Interface, namespace string) ([]ConfigMapSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	list, err := client.CoreV1().ConfigMaps(targetNS).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]ConfigMapSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toConfigMapSummary(&list.Items[i]))
	}
	slices.SortFunc(items, func(a, b ConfigMapSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// GetConfigMap 获取 ConfigMap 完整数据与干净 YAML。
func GetConfigMap(ctx context.Context, client kubernetes.Interface, namespace, name string) (ConfigMapDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return ConfigMapDetail{}, err
	}
	cm, err := client.CoreV1().ConfigMaps(namespace).Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return ConfigMapDetail{}, err
	}

	clean := cm.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"}
	clean.ManagedFields = nil
	rawYAML, err := yaml.Marshal(clean)
	if err != nil {
		return ConfigMapDetail{}, fmt.Errorf("marshal configmap yaml: %w", err)
	}

	return ConfigMapDetail{
		ConfigMapSummary: toConfigMapSummary(cm),
		Annotations:      copyStringMap(cm.Annotations),
		Data:             copyStringMap(cm.Data),
		YAML:             string(rawYAML),
	}, nil
}

// ListSecrets 查询命名空间（或全部命名空间 _all）下的 Secret 脱敏摘要列表（绝不返回明文值）。
func ListSecrets(ctx context.Context, client kubernetes.Interface, namespace string) ([]SecretSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	list, err := client.CoreV1().Secrets(targetNS).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]SecretSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toSecretSummary(&list.Items[i]))
	}
	slices.SortFunc(items, func(a, b SecretSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// GetSecretMasked 获取默认脱敏的 Secret 详情（YAML 中的敏感值与 last-applied-configuration 注解均脱敏）。
func GetSecretMasked(ctx context.Context, client kubernetes.Interface, namespace, name string) (SecretDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return SecretDetail{}, err
	}
	secret, err := client.CoreV1().Secrets(namespace).Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return SecretDetail{}, err
	}

	clean := secret.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"}
	clean.ManagedFields = nil
	if len(clean.Data) > 0 || len(clean.StringData) > 0 {
		redacted := make(map[string]string, len(clean.Data)+len(clean.StringData))
		for k := range clean.Data {
			redacted[k] = secretRedactedValue
		}
		for k := range clean.StringData {
			redacted[k] = secretRedactedValue
		}
		clean.StringData = redacted
		clean.Data = nil
	}
	if clean.Annotations != nil {
		if _, ok := clean.Annotations[corev1.LastAppliedConfigAnnotation]; ok {
			clean.Annotations[corev1.LastAppliedConfigAnnotation] = secretRedactedValue
		}
	}
	rawYAML, err := yaml.Marshal(clean)
	if err != nil {
		return SecretDetail{}, fmt.Errorf("marshal secret yaml: %w", err)
	}

	anns := copyStringMap(secret.Annotations)
	if _, ok := anns[corev1.LastAppliedConfigAnnotation]; ok {
		anns[corev1.LastAppliedConfigAnnotation] = secretRedactedValue
	}

	return SecretDetail{
		SecretSummary: toSecretSummary(secret),
		Annotations:   anns,
		YAML:          string(rawYAML),
	}, nil
}

// RevealSecretValues 按需解码读取 Secret 键值对（供具有敏感权限的运维人员确认后查看）。
func RevealSecretValues(ctx context.Context, client kubernetes.Interface, namespace, name string) (SecretRevealResult, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return SecretRevealResult{}, err
	}
	secret, err := client.CoreV1().Secrets(namespace).Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return SecretRevealResult{}, err
	}

	keys := sortedSecretKeys(secret)
	entries := make([]SecretRevealEntry, 0, len(keys))
	for _, k := range keys {
		raw := secret.Data[k]
		if utf8.Valid(raw) {
			entries = append(entries, SecretRevealEntry{Key: k, Value: string(raw), Binary: false})
		} else {
			entries = append(entries, SecretRevealEntry{Key: k, Value: fmt.Sprintf("<binary %d bytes>", len(raw)), Binary: true})
		}
	}
	return SecretRevealResult{
		Name:      secret.Name,
		Namespace: secret.Namespace,
		Type:      string(secret.Type),
		Entries:   entries,
	}, nil
}

func toServiceSummary(svc *corev1.Service) ServiceSummary {
	ports := make([]ServicePortItem, 0, len(svc.Spec.Ports))
	for _, p := range svc.Spec.Ports {
		proto := string(p.Protocol)
		if proto == "" {
			proto = "TCP"
		}
		target := p.TargetPort.String()
		if target == "" || target == "0" {
			target = strconv.Itoa(int(p.Port))
		}
		ports = append(ports, ServicePortItem{
			Name:       p.Name,
			Protocol:   proto,
			Port:       p.Port,
			TargetPort: target,
			NodePort:   p.NodePort,
		})
	}
	extIPs := append([]string{}, svc.Spec.ExternalIPs...)
	for _, ing := range svc.Status.LoadBalancer.Ingress {
		if ing.IP != "" {
			extIPs = append(extIPs, ing.IP)
		} else if ing.Hostname != "" {
			extIPs = append(extIPs, ing.Hostname)
		}
	}
	if svc.Spec.ExternalName != "" {
		extIPs = append(extIPs, svc.Spec.ExternalName)
	}
	svcType := string(svc.Spec.Type)
	if svcType == "" {
		svcType = string(corev1.ServiceTypeClusterIP)
	}
	return ServiceSummary{
		Name:        svc.Name,
		Namespace:   svc.Namespace,
		Type:        svcType,
		ClusterIP:   svc.Spec.ClusterIP,
		ExternalIPs: extIPs,
		Ports:       ports,
		Selector:    copyStringMap(svc.Spec.Selector),
		Labels:      copyStringMap(svc.Labels),
		CreatedAt:   svc.CreationTimestamp.Time,
	}
}

func endpointAddress(addr corev1.EndpointAddress, ready bool) ServiceEndpointAddress {
	item := ServiceEndpointAddress{
		IP:    addr.IP,
		Ready: ready,
	}
	if addr.NodeName != nil {
		item.NodeName = *addr.NodeName
	}
	if addr.TargetRef != nil && addr.TargetRef.Kind == "Pod" {
		item.PodName = addr.TargetRef.Name
	}
	return item
}

func toConfigMapSummary(cm *corev1.ConfigMap) ConfigMapSummary {
	keys := make([]string, 0, len(cm.Data))
	for k := range cm.Data {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	binKeys := make([]string, 0, len(cm.BinaryData))
	for k := range cm.BinaryData {
		binKeys = append(binKeys, k)
	}
	slices.Sort(binKeys)

	immutable := cm.Immutable != nil && *cm.Immutable
	return ConfigMapSummary{
		Name:       cm.Name,
		Namespace:  cm.Namespace,
		Keys:       keys,
		BinaryKeys: binKeys,
		DataCount:  len(keys) + len(binKeys),
		Immutable:  immutable,
		Labels:     copyStringMap(cm.Labels),
		CreatedAt:  cm.CreationTimestamp.Time,
	}
}

func toSecretSummary(secret *corev1.Secret) SecretSummary {
	keys := sortedSecretKeys(secret)
	immutable := secret.Immutable != nil && *secret.Immutable
	return SecretSummary{
		Name:      secret.Name,
		Namespace: secret.Namespace,
		Type:      string(secret.Type),
		Keys:      keys,
		DataCount: len(keys),
		Immutable: immutable,
		Labels:    copyStringMap(secret.Labels),
		CreatedAt: secret.CreationTimestamp.Time,
	}
}

func sortedSecretKeys(secret *corev1.Secret) []string {
	keys := make([]string, 0, len(secret.Data))
	for k := range secret.Data {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
