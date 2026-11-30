package kubeclient

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

// IngressRuleItem 描述单条 Ingress HTTP 路由转发规则。
type IngressRuleItem struct {
	Host        string `json:"host"`
	Path        string `json:"path"`
	PathType    string `json:"path_type"`
	ServiceName string `json:"service_name"`
	ServicePort string `json:"service_port"`
}

// IngressSummary 表示 networking.k8s.io/v1 Ingress 列表摘要。
type IngressSummary struct {
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	IngressClass string            `json:"ingress_class"`
	Hosts        []string          `json:"hosts"`
	Addresses    []string          `json:"addresses"`
	TLS          bool              `json:"tls"`
	Rules        []IngressRuleItem `json:"rules"`
	Labels       map[string]string `json:"labels"`
	CreatedAt    time.Time         `json:"created_at"`
}

// IngressDetail 表示 Ingress 详情与干净 YAML。
type IngressDetail struct {
	IngressSummary
	TLSHosts    []string          `json:"tls_hosts"`
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// PVCSummary 表示 PersistentVolumeClaim 列表摘要。
type PVCSummary struct {
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	Status       string            `json:"status"`
	VolumeName   string            `json:"volume_name"`
	StorageClass string            `json:"storage_class"`
	Capacity     string            `json:"capacity"`
	AccessModes  []string          `json:"access_modes"`
	VolumeMode   string            `json:"volume_mode"`
	MountedBy    []string          `json:"mounted_by"`
	Labels       map[string]string `json:"labels"`
	CreatedAt    time.Time         `json:"created_at"`
}

// PVCDetail 表示 PVC 详情与干净 YAML。
type PVCDetail struct {
	PVCSummary
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// StorageClassSummary 表示集群级 StorageClass 列表摘要。
type StorageClassSummary struct {
	Name                 string            `json:"name"`
	Provisioner          string            `json:"provisioner"`
	ReclaimPolicy        string            `json:"reclaim_policy"`
	VolumeBindingMode    string            `json:"volume_binding_mode"`
	AllowVolumeExpansion bool              `json:"allow_volume_expansion"`
	IsDefault            bool              `json:"is_default"`
	Labels               map[string]string `json:"labels"`
	CreatedAt            time.Time         `json:"created_at"`
}

// StorageClassDetail 表示 StorageClass 详情与干净 YAML。
type StorageClassDetail struct {
	StorageClassSummary
	Parameters   map[string]string `json:"parameters"`
	MountOptions []string          `json:"mount_options"`
	Annotations  map[string]string `json:"annotations"`
	YAML         string            `json:"yaml"`
}

// ListIngresses 查询命名空间（或 _all）下的 Ingress 列表。
func ListIngresses(ctx context.Context, client kubernetes.Interface, namespace string) ([]IngressSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	list, err := client.NetworkingV1().Ingresses(targetNS).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]IngressSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toIngressSummary(&list.Items[i]))
	}
	sortIngresses(items)
	return items, nil
}

// GetIngress 获取单个 Ingress 详情与干净 YAML。
func GetIngress(ctx context.Context, client kubernetes.Interface, namespace, name string) (IngressDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return IngressDetail{}, err
	}
	ing, err := client.NetworkingV1().Ingresses(namespace).Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return IngressDetail{}, err
	}
	tlsHosts := make([]string, 0)
	for _, t := range ing.Spec.TLS {
		tlsHosts = append(tlsHosts, t.Hosts...)
	}
	clean := ing.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "Ingress"}
	clean.ManagedFields = nil
	rawYAML, _ := yaml.Marshal(clean)

	return IngressDetail{
		IngressSummary: toIngressSummary(ing),
		TLSHosts:       tlsHosts,
		Annotations:    copyStringMap(ing.Annotations),
		YAML:           string(rawYAML),
	}, nil
}

// ListPVCs 查询命名空间（或 _all）下的 PVC 列表并关联挂载它的活跃 Pod。
func ListPVCs(ctx context.Context, client kubernetes.Interface, namespace string) ([]PVCSummary, error) {
	targetNS, err := resolveListNamespace(namespace)
	if err != nil {
		return nil, err
	}
	list, err := client.CoreV1().PersistentVolumeClaims(targetNS).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	podsList, _ := client.CoreV1().Pods(targetNS).List(ctx, metav1.ListOptions{})
	mountedBy := mapMountedPodsByPVC(podsList)

	items := make([]PVCSummary, 0, len(list.Items))
	for i := range list.Items {
		pvc := &list.Items[i]
		items = append(items, toPVCSummary(pvc, mountedBy[pvc.Namespace+"/"+pvc.Name]))
	}
	sortPVCs(items)
	return items, nil
}

// GetPVC 获取单个 PVC 详情与干净 YAML。
func GetPVC(ctx context.Context, client kubernetes.Interface, namespace, name string) (PVCDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return PVCDetail{}, err
	}
	pvc, err := client.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return PVCDetail{}, err
	}
	podsList, _ := client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	mountedBy := mapMountedPodsByPVC(podsList)

	clean := pvc.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"}
	clean.ManagedFields = nil
	rawYAML, _ := yaml.Marshal(clean)

	return PVCDetail{
		PVCSummary:  toPVCSummary(pvc, mountedBy[pvc.Namespace+"/"+pvc.Name]),
		Annotations: copyStringMap(pvc.Annotations),
		YAML:        string(rawYAML),
	}, nil
}

// ListStorageClasses 查询集群级 StorageClass 列表。
func ListStorageClasses(ctx context.Context, client kubernetes.Interface) ([]StorageClassSummary, error) {
	list, err := client.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]StorageClassSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toStorageClassSummary(&list.Items[i]))
	}
	sortStorageClasses(items)
	return items, nil
}

// GetStorageClass 获取单个 StorageClass 详情与干净 YAML。
func GetStorageClass(ctx context.Context, client kubernetes.Interface, name string) (StorageClassDetail, error) {
	sc, err := client.StorageV1().StorageClasses().Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return StorageClassDetail{}, err
	}
	clean := sc.DeepCopy()
	clean.TypeMeta = metav1.TypeMeta{APIVersion: "storage.k8s.io/v1", Kind: "StorageClass"}
	clean.ManagedFields = nil
	rawYAML, _ := yaml.Marshal(clean)

	return StorageClassDetail{
		StorageClassSummary: toStorageClassSummary(sc),
		Parameters:          copyStringMap(sc.Parameters),
		MountOptions:        append([]string{}, sc.MountOptions...),
		Annotations:         copyStringMap(sc.Annotations),
		YAML:                string(rawYAML),
	}, nil
}

func toIngressSummary(ing *networkingv1.Ingress) IngressSummary {
	var className string
	if ing.Spec.IngressClassName != nil {
		className = *ing.Spec.IngressClassName
	} else if v := ing.Annotations["kubernetes.io/ingress.class"]; v != "" {
		className = v
	}

	hostSet := make(map[string]struct{})
	hosts := make([]string, 0)
	rules := make([]IngressRuleItem, 0)
	for _, r := range ing.Spec.Rules {
		if r.Host != "" {
			if _, ok := hostSet[r.Host]; !ok {
				hostSet[r.Host] = struct{}{}
				hosts = append(hosts, r.Host)
			}
		}
		if r.HTTP == nil {
			continue
		}
		for _, p := range r.HTTP.Paths {
			pt := "Prefix"
			if p.PathType != nil {
				pt = string(*p.PathType)
			}
			var svcName, svcPort string
			if p.Backend.Service != nil {
				svcName = p.Backend.Service.Name
				if p.Backend.Service.Port.Name != "" {
					svcPort = p.Backend.Service.Port.Name
				} else if p.Backend.Service.Port.Number > 0 {
					svcPort = strconv.Itoa(int(p.Backend.Service.Port.Number))
				}
			}
			rules = append(rules, IngressRuleItem{
				Host:        r.Host,
				Path:        p.Path,
				PathType:    pt,
				ServiceName: svcName,
				ServicePort: svcPort,
			})
		}
	}

	if ing.Spec.DefaultBackend != nil && ing.Spec.DefaultBackend.Service != nil {
		svc := ing.Spec.DefaultBackend.Service
		var svcPort string
		if svc.Port.Name != "" {
			svcPort = svc.Port.Name
		} else if svc.Port.Number > 0 {
			svcPort = strconv.Itoa(int(svc.Port.Number))
		}
		rules = append(rules, IngressRuleItem{
			Host:        "*",
			Path:        "/*",
			PathType:    "DefaultBackend",
			ServiceName: svc.Name,
			ServicePort: svcPort,
		})
	}

	addrs := make([]string, 0, len(ing.Status.LoadBalancer.Ingress))
	for _, lb := range ing.Status.LoadBalancer.Ingress {
		if lb.IP != "" {
			addrs = append(addrs, lb.IP)
		} else if lb.Hostname != "" {
			addrs = append(addrs, lb.Hostname)
		}
	}

	return IngressSummary{
		Name:         ing.Name,
		Namespace:    ing.Namespace,
		IngressClass: className,
		Hosts:        hosts,
		Addresses:    addrs,
		TLS:          len(ing.Spec.TLS) > 0,
		Rules:        rules,
		Labels:       copyStringMap(ing.Labels),
		CreatedAt:    ing.CreationTimestamp.Time,
	}
}

func toPVCSummary(pvc *corev1.PersistentVolumeClaim, mountedBy []string) PVCSummary {
	status := string(pvc.Status.Phase)
	if pvc.DeletionTimestamp != nil {
		status = "Terminating"
	} else if status == "" {
		status = string(corev1.ClaimPending)
	}
	var storageClass string
	if pvc.Spec.StorageClassName != nil {
		storageClass = *pvc.Spec.StorageClassName
	} else if v := pvc.Annotations["volume.beta.kubernetes.io/storage-class"]; v != "" {
		storageClass = v
	}

	capacity := ""
	if q, ok := pvc.Status.Capacity[corev1.ResourceStorage]; ok {
		capacity = q.String()
	} else if q, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
		capacity = q.String()
	}

	modes := make([]string, 0, len(pvc.Spec.AccessModes))
	for _, m := range pvc.Spec.AccessModes {
		switch m {
		case corev1.ReadWriteOnce:
			modes = append(modes, "RWO")
		case corev1.ReadOnlyMany:
			modes = append(modes, "ROX")
		case corev1.ReadWriteMany:
			modes = append(modes, "RWX")
		case corev1.ReadWriteOncePod:
			modes = append(modes, "RWOP")
		default:
			modes = append(modes, string(m))
		}
	}

	volMode := string(corev1.PersistentVolumeFilesystem)
	if pvc.Spec.VolumeMode != nil && *pvc.Spec.VolumeMode != "" {
		volMode = string(*pvc.Spec.VolumeMode)
	}
	mounted := append([]string{}, mountedBy...)
	slices.Sort(mounted)

	return PVCSummary{
		Name:         pvc.Name,
		Namespace:    pvc.Namespace,
		Status:       status,
		VolumeName:   pvc.Spec.VolumeName,
		StorageClass: storageClass,
		Capacity:     capacity,
		AccessModes:  modes,
		VolumeMode:   volMode,
		MountedBy:    mounted,
		Labels:       copyStringMap(pvc.Labels),
		CreatedAt:    pvc.CreationTimestamp.Time,
	}
}

func toStorageClassSummary(sc *storagev1.StorageClass) StorageClassSummary {
	reclaim := string(corev1.PersistentVolumeReclaimDelete)
	if sc.ReclaimPolicy != nil && *sc.ReclaimPolicy != "" {
		reclaim = string(*sc.ReclaimPolicy)
	}
	binding := string(storagev1.VolumeBindingImmediate)
	if sc.VolumeBindingMode != nil && *sc.VolumeBindingMode != "" {
		binding = string(*sc.VolumeBindingMode)
	}
	isDefault := sc.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" ||
		sc.Annotations["storageclass.beta.kubernetes.io/is-default-class"] == "true"
	allowExpand := sc.AllowVolumeExpansion != nil && *sc.AllowVolumeExpansion

	return StorageClassSummary{
		Name:                 sc.Name,
		Provisioner:          sc.Provisioner,
		ReclaimPolicy:        reclaim,
		VolumeBindingMode:    binding,
		AllowVolumeExpansion: allowExpand,
		IsDefault:            isDefault,
		Labels:               copyStringMap(sc.Labels),
		CreatedAt:            sc.CreationTimestamp.Time,
	}
}

func mapMountedPodsByPVC(list *corev1.PodList) map[string][]string {
	if list == nil {
		return nil
	}
	ptrs := make([]*corev1.Pod, 0, len(list.Items))
	for i := range list.Items {
		ptrs = append(ptrs, &list.Items[i])
	}
	return mapMountedPodsByPVCPtrs(ptrs)
}

func mapMountedPodsByPVCPtrs(pods []*corev1.Pod) map[string][]string {
	out := make(map[string][]string)
	seen := make(map[string]map[string]struct{})
	for _, pod := range pods {
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		for _, v := range pod.Spec.Volumes {
			if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName != "" {
				key := fmt.Sprintf("%s/%s", pod.Namespace, v.PersistentVolumeClaim.ClaimName)
				if seen[key] == nil {
					seen[key] = make(map[string]struct{})
				}
				if _, dup := seen[key][pod.Name]; dup {
					continue
				}
				seen[key][pod.Name] = struct{}{}
				out[key] = append(out[key], pod.Name)
			}
		}
	}
	return out
}

func sortIngresses(items []IngressSummary) {
	slices.SortFunc(items, func(a, b IngressSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
}

func sortPVCs(items []PVCSummary) {
	slices.SortFunc(items, func(a, b PVCSummary) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
}

func sortStorageClasses(items []StorageClassSummary) {
	slices.SortFunc(items, func(a, b StorageClassSummary) int {
		if a.IsDefault != b.IsDefault {
			if a.IsDefault {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
}
