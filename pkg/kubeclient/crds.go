package kubeclient

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/yaml"
)

var crdGVR = schema.GroupVersionResource{
	Group:    "apiextensions.k8s.io",
	Version:  "v1",
	Resource: "customresourcedefinitions",
}

// CRDSummary 描述集群中已安装的 CustomResourceDefinition 元数据。
type CRDSummary struct {
	Name             string    `json:"name"`
	Group            string    `json:"group"`
	Kind             string    `json:"kind"`
	Plural           string    `json:"plural"`
	Scope            string    `json:"scope"`
	PreferredVersion string    `json:"preferred_version"`
	Versions         []string  `json:"versions"`
	ShortNames       []string  `json:"short_names"`
	Categories       []string  `json:"categories"`
	Established      bool      `json:"established"`
	CreatedAt        time.Time `json:"created_at"`
}

// CustomObjectSummary 描述单个 CR 自定义资源实例列表项。
type CustomObjectSummary struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace,omitempty"`
	APIVersion string            `json:"api_version"`
	Kind       string            `json:"kind"`
	Status     string            `json:"status,omitempty"`
	Labels     map[string]string `json:"labels"`
	CreatedAt  time.Time         `json:"created_at"`
}

// CustomObjectDetail 描述单个 CR 自定义资源实例完整详情与原生 YAML。
type CustomObjectDetail struct {
	CustomObjectSummary
	Annotations map[string]string `json:"annotations"`
	YAML        string            `json:"yaml"`
}

// ListCRDs 列出集群内所有 CustomResourceDefinition（apiextensions.k8s.io/v1）。
func ListCRDs(ctx context.Context, dynClient dynamic.Interface) ([]CRDSummary, error) {
	list, err := dynClient.Resource(crdGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]CRDSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, parseCRDSummary(&list.Items[i]))
	}
	slices.SortFunc(items, func(a, b CRDSummary) int {
		if c := cmp.Compare(a.Group, b.Group); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// GetCRD 获取指定名称的 CustomResourceDefinition 元数据。
func GetCRD(ctx context.Context, dynClient dynamic.Interface, crdName string) (CRDSummary, error) {
	crdName = strings.TrimSpace(crdName)
	if crdName == "" {
		return CRDSummary{}, fmt.Errorf("%w: crd name is required", ErrInvalidYAMLPayload)
	}
	obj, err := dynClient.Resource(crdGVR).Get(ctx, crdName, metav1.GetOptions{})
	if err != nil {
		return CRDSummary{}, err
	}
	return parseCRDSummary(obj), nil
}

// ListCustomObjects 列出指定 CRD 下的全部 CR 实例；Cluster 作用域 CRD 自动忽略 namespace。
func ListCustomObjects(
	ctx context.Context,
	dynClient dynamic.Interface,
	crd CRDSummary,
	version string,
	namespace string,
) ([]CustomObjectSummary, error) {
	gvr, err := resolveCRDGVR(crd, version)
	if err != nil {
		return nil, err
	}
	ri := dynamicResourceForCRD(dynClient, gvr, crd.Scope, namespace)
	list, err := ri.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]CustomObjectSummary, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, toCustomObjectSummary(&list.Items[i]))
	}
	slices.SortFunc(items, func(a, b CustomObjectSummary) int {
		if c := cmp.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return items, nil
}

// GetCustomObject 获取单个 CR 实例详情及原生 YAML。
func GetCustomObject(
	ctx context.Context,
	dynClient dynamic.Interface,
	crd CRDSummary,
	version string,
	namespace string,
	name string,
) (CustomObjectDetail, error) {
	gvr, err := resolveCRDGVR(crd, version)
	if err != nil {
		return CustomObjectDetail{}, err
	}
	ri, err := dynamicResourceForObject(dynClient, gvr, crd.Scope, namespace)
	if err != nil {
		return CustomObjectDetail{}, err
	}
	obj, err := ri.Get(ctx, strings.TrimSpace(name), metav1.GetOptions{})
	if err != nil {
		return CustomObjectDetail{}, err
	}
	return toCustomObjectDetail(obj)
}

// ApplyCustomObjectYAML 在线更新单个 CR 实例 YAML。
func ApplyCustomObjectYAML(
	ctx context.Context,
	dynClient dynamic.Interface,
	crd CRDSummary,
	version string,
	namespace string,
	name string,
	rawYAML string,
) (CustomObjectDetail, error) {
	gvr, err := resolveCRDGVR(crd, version)
	if err != nil {
		return CustomObjectDetail{}, err
	}
	ri, err := dynamicResourceForObject(dynClient, gvr, crd.Scope, namespace)
	if err != nil {
		return CustomObjectDetail{}, err
	}

	var raw map[string]any
	if err := yaml.UnmarshalStrict([]byte(rawYAML), &raw); err != nil || len(raw) == 0 {
		if err != nil {
			return CustomObjectDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		return CustomObjectDetail{}, fmt.Errorf("%w: invalid custom resource YAML", ErrInvalidYAMLPayload)
	}
	if metaRaw, hasMeta := raw["metadata"]; hasMeta && metaRaw != nil {
		metaBytes, marshalErr := yaml.Marshal(metaRaw)
		if marshalErr != nil {
			return CustomObjectDetail{}, fmt.Errorf("%w: invalid metadata: %w", ErrInvalidYAMLPayload, marshalErr)
		}
		var strictMeta metav1.ObjectMeta
		if metaErr := yaml.UnmarshalStrict(metaBytes, &strictMeta); metaErr != nil {
			return CustomObjectDetail{}, fmt.Errorf("%w: invalid metadata: %w", ErrInvalidYAMLPayload, metaErr)
		}
	}
	obj := &unstructured.Unstructured{Object: raw}
	obj.SetManagedFields(nil)

	if objKind := strings.TrimSpace(obj.GetKind()); objKind == "" {
		if crd.Kind != "" {
			obj.SetKind(crd.Kind)
		}
	} else if crd.Kind != "" && objKind != crd.Kind {
		return CustomObjectDetail{}, fmt.Errorf("%w: kind (%s) does not match CRD kind (%s)", ErrInvalidYAMLPayload, objKind, crd.Kind)
	}

	expectedAPIVersion := gvr.Version
	if gvr.Group != "" {
		expectedAPIVersion = gvr.Group + "/" + gvr.Version
	}
	if objAPIVersion := strings.TrimSpace(obj.GetAPIVersion()); objAPIVersion == "" {
		obj.SetAPIVersion(expectedAPIVersion)
	} else if objAPIVersion != expectedAPIVersion {
		return CustomObjectDetail{}, fmt.Errorf("%w: apiVersion (%s) does not match target (%s)", ErrInvalidYAMLPayload, objAPIVersion, expectedAPIVersion)
	}

	targetName := strings.TrimSpace(name)
	if obj.GetName() == "" {
		obj.SetName(targetName)
	} else if obj.GetName() != targetName {
		return CustomObjectDetail{}, fmt.Errorf("%w: metadata.name (%s) does not match target (%s)", ErrInvalidYAMLPayload, obj.GetName(), targetName)
	}
	if strings.EqualFold(crd.Scope, "Namespaced") {
		targetNS := strings.TrimSpace(namespace)
		if obj.GetNamespace() == "" {
			obj.SetNamespace(targetNS)
		} else if obj.GetNamespace() != targetNS {
			return CustomObjectDetail{}, fmt.Errorf("%w: metadata.namespace (%s) does not match target (%s)", ErrInvalidYAMLPayload, obj.GetNamespace(), targetNS)
		}
	} else {
		if strings.TrimSpace(obj.GetNamespace()) != "" {
			return CustomObjectDetail{}, fmt.Errorf("%w: metadata.namespace is not allowed for cluster-scoped CRD %s", ErrInvalidYAMLPayload, crd.Name)
		}
		unstructured.RemoveNestedField(obj.Object, "metadata", "namespace")
	}

	if strings.TrimSpace(obj.GetResourceVersion()) == "" {
		cur, getErr := ri.Get(ctx, targetName, metav1.GetOptions{})
		if getErr != nil {
			return CustomObjectDetail{}, getErr
		}
		obj.SetResourceVersion(cur.GetResourceVersion())
	}

	updated, err := ri.Update(ctx, obj, metav1.UpdateOptions{})
	if err != nil {
		return CustomObjectDetail{}, err
	}
	return toCustomObjectDetail(updated)
}

// DeleteCustomObject 删除单个 CR 实例。
func DeleteCustomObject(
	ctx context.Context,
	dynClient dynamic.Interface,
	crd CRDSummary,
	version string,
	namespace string,
	name string,
) error {
	gvr, err := resolveCRDGVR(crd, version)
	if err != nil {
		return err
	}
	ri, err := dynamicResourceForObject(dynClient, gvr, crd.Scope, namespace)
	if err != nil {
		return err
	}
	return ri.Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

func parseCRDSummary(obj *unstructured.Unstructured) CRDSummary {
	group, _, _ := unstructured.NestedString(obj.Object, "spec", "group")
	scope, _, _ := unstructured.NestedString(obj.Object, "spec", "scope")
	kind, _, _ := unstructured.NestedString(obj.Object, "spec", "names", "kind")
	plural, _, _ := unstructured.NestedString(obj.Object, "spec", "names", "plural")
	shortNames, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "names", "shortNames")
	categories, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "names", "categories")

	rawVersions, _, _ := unstructured.NestedSlice(obj.Object, "spec", "versions")
	versions := make([]string, 0, len(rawVersions))
	preferred := ""
	for _, entry := range rawVersions {
		vm, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		vName, _ := vm["name"].(string)
		served, _ := vm["served"].(bool)
		storage, _ := vm["storage"].(bool)
		if vName == "" || !served {
			continue
		}
		versions = append(versions, vName)
		if storage {
			preferred = vName
		}
	}
	if preferred == "" && len(versions) > 0 {
		preferred = versions[0]
	}

	established := false
	if conds, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions"); len(conds) > 0 {
		for _, c := range conds {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if cm["type"] == "Established" && cm["status"] == "True" {
				established = true
				break
			}
		}
	}

	return CRDSummary{
		Name:             obj.GetName(),
		Group:            group,
		Kind:             kind,
		Plural:           plural,
		Scope:            scope,
		PreferredVersion: preferred,
		Versions:         versions,
		ShortNames:       shortNames,
		Categories:       categories,
		Established:      established,
		CreatedAt:        obj.GetCreationTimestamp().Time,
	}
}

func resolveCRDGVR(crd CRDSummary, version string) (schema.GroupVersionResource, error) {
	v := strings.TrimSpace(version)
	if v == "" {
		v = crd.PreferredVersion
	}
	if v == "" || crd.Plural == "" {
		return schema.GroupVersionResource{}, fmt.Errorf("%w: CRD %s has no served version", ErrInvalidYAMLPayload, crd.Name)
	}
	if len(crd.Versions) > 0 && !slices.Contains(crd.Versions, v) {
		return schema.GroupVersionResource{}, fmt.Errorf("%w: version %s is not served by CRD %s", ErrInvalidYAMLPayload, v, crd.Name)
	}
	return schema.GroupVersionResource{
		Group:    crd.Group,
		Version:  v,
		Resource: crd.Plural,
	}, nil
}

func dynamicResourceForCRD(dynClient dynamic.Interface, gvr schema.GroupVersionResource, scope, namespace string) dynamic.ResourceInterface {
	if !strings.EqualFold(scope, "Namespaced") {
		return dynClient.Resource(gvr)
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == AllNamespaces {
		return dynClient.Resource(gvr).Namespace(metav1.NamespaceAll)
	}
	return dynClient.Resource(gvr).Namespace(ns)
}

func dynamicResourceForObject(dynClient dynamic.Interface, gvr schema.GroupVersionResource, scope, namespace string) (dynamic.ResourceInterface, error) {
	if !strings.EqualFold(scope, "Namespaced") {
		return dynClient.Resource(gvr), nil
	}
	ns := strings.TrimSpace(namespace)
	if ns == "" || ns == AllNamespaces {
		return nil, fmt.Errorf("%w: namespace is required for namespaced custom resource", ErrInvalidNamespaceName)
	}
	if err := ValidateNamespaceName(ns); err != nil {
		return nil, err
	}
	return dynClient.Resource(gvr).Namespace(ns), nil
}

func extractCustomObjectStatus(obj *unstructured.Unstructured) string {
	if phase, found, _ := unstructured.NestedString(obj.Object, "status", "phase"); found && phase != "" {
		return phase
	}
	if state, found, _ := unstructured.NestedString(obj.Object, "status", "state"); found && state != "" {
		return state
	}
	if conds, found, _ := unstructured.NestedSlice(obj.Object, "status", "conditions"); found {
		for _, c := range conds {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			cType, _ := cm["type"].(string)
			cStatus, _ := cm["status"].(string)
			if strings.EqualFold(cType, "Ready") || strings.EqualFold(cType, "Synced") {
				if strings.EqualFold(cStatus, "True") {
					return "Ready"
				}
				if reason, _ := cm["reason"].(string); reason != "" {
					return reason
				}
				return "NotReady"
			}
		}
	}
	return ""
}

func toCustomObjectSummary(obj *unstructured.Unstructured) CustomObjectSummary {
	return CustomObjectSummary{
		Name:       obj.GetName(),
		Namespace:  obj.GetNamespace(),
		APIVersion: obj.GetAPIVersion(),
		Kind:       obj.GetKind(),
		Status:     extractCustomObjectStatus(obj),
		Labels:     copyStringMap(obj.GetLabels()),
		CreatedAt:  obj.GetCreationTimestamp().Time,
	}
}

func toCustomObjectDetail(obj *unstructured.Unstructured) (CustomObjectDetail, error) {
	clone := obj.DeepCopy()
	clone.SetManagedFields(nil)
	rawYAML, err := yaml.Marshal(clone.Object)
	if err != nil {
		return CustomObjectDetail{}, err
	}
	return CustomObjectDetail{
		CustomObjectSummary: toCustomObjectSummary(obj),
		Annotations:         copyStringMap(obj.GetAnnotations()),
		YAML:                string(rawYAML),
	}, nil
}
