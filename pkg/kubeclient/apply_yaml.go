package kubeclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
)

// ApplyYAMLItemResult 描述多文档 YAML Apply 中单个资源的校验或应用结果。
type ApplyYAMLItemResult struct {
	APIVersion string `json:"api_version"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
	Action     string `json:"action"`
}

// ApplyYAMLResult 汇总多文档 YAML Apply（或 Dry-Run 预检）结果。
type ApplyYAMLResult struct {
	DryRun bool                  `json:"dry_run"`
	Items  []ApplyYAMLItemResult `json:"items"`
}

// ParseMultiDocYAML 将包含 `---` 分隔符的多文档 YAML/JSON 解析为 Unstructured 对象切片。
func ParseMultiDocYAML(rawYAML string) ([]*unstructured.Unstructured, error) {
	rawYAML = strings.TrimSpace(rawYAML)
	if rawYAML == "" {
		return nil, fmt.Errorf("%w: YAML content is empty", ErrInvalidYAMLPayload)
	}
	decoder := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader([]byte(rawYAML)), 4096)
	objs := make([]*unstructured.Unstructured, 0)
	for {
		var raw map[string]any
		err := decoder.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
		}
		if len(raw) == 0 {
			continue
		}
		obj := &unstructured.Unstructured{Object: raw}
		gvk := obj.GroupVersionKind()
		if gvk.Version == "" || gvk.Kind == "" {
			return nil, fmt.Errorf("%w: each YAML document must specify apiVersion and kind", ErrInvalidYAMLPayload)
		}
		if strings.TrimSpace(obj.GetName()) == "" {
			return nil, fmt.Errorf("%w: %s is missing metadata.name", ErrInvalidYAMLPayload, gvk.Kind)
		}
		objs = append(objs, obj)
	}
	if len(objs) == 0 {
		return nil, fmt.Errorf("%w: no valid Kubernetes resource documents found", ErrInvalidYAMLPayload)
	}
	return objs, nil
}

const (
	discoveryCacheTTL        = 5 * time.Minute
	discoveryRefreshCooldown = 15 * time.Second
)

type discoveryApplyCache struct {
	mu            sync.Mutex
	dynClient     dynamic.Interface
	mapper        apimeta.RESTMapper
	expiresAt     time.Time
	lastRefreshAt time.Time
}

func (c *discoveryApplyCache) getDynamicClient(restCfg *rest.Config) (dynamic.Interface, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dynClient != nil {
		return c.dynClient, nil
	}
	dynClient, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		return nil, err
	}
	c.dynClient = dynClient
	return dynClient, nil
}

// ApplyObjectValidator 在 RESTMapping 解析后、实际提交 Apply 前对每个资源对象执行权限/数据范围预检。
// namespace 对于命名空间级资源为实际生效的命名空间（含 defaultNamespace 兜底），对于集群级资源为空字符串。
type ApplyObjectValidator func(gvk schema.GroupVersionKind, mapping *apimeta.RESTMapping, namespace string, obj *unstructured.Unstructured) error

func (c *discoveryApplyCache) getOrBuild(restCfg *rest.Config, forceRefresh bool) (dynamic.Interface, apimeta.RESTMapper, error) {
	now := time.Now()
	c.mu.Lock()
	cachedDyn := c.dynClient
	cachedMapper := c.mapper
	if cachedDyn != nil && cachedMapper != nil {
		if !forceRefresh && now.Before(c.expiresAt) {
			c.mu.Unlock()
			return cachedDyn, cachedMapper, nil
		}
		if forceRefresh && !c.lastRefreshAt.IsZero() && now.Sub(c.lastRefreshAt) < discoveryRefreshCooldown {
			c.mu.Unlock()
			return cachedDyn, cachedMapper, nil
		}
	}
	c.mu.Unlock()

	discoClient, err := discovery.NewDiscoveryClientForConfig(restCfg)
	if err != nil {
		return nil, nil, err
	}
	groupResources, err := restmapper.GetAPIGroupResources(discoClient)
	if err != nil && (!discovery.IsGroupDiscoveryFailedError(err) || len(groupResources) == 0) {
		return nil, nil, err
	}
	mapper := restmapper.NewDiscoveryRESTMapper(groupResources)

	dynClient := cachedDyn
	if dynClient == nil {
		dynClient, err = dynamic.NewForConfig(restCfg)
		if err != nil {
			return nil, nil, err
		}
	}

	refreshedAt := time.Now()
	c.mu.Lock()
	if c.dynClient == nil {
		c.dynClient = dynClient
	} else {
		dynClient = c.dynClient
	}
	c.mapper = mapper
	c.expiresAt = refreshedAt.Add(discoveryCacheTTL)
	c.lastRefreshAt = refreshedAt
	c.mu.Unlock()
	return dynClient, mapper, nil
}

// Apply 使用缓存的 RESTMapper 与 Dynamic Client 执行 Apply；遇到新安装的 CRD 未命中时自动刷新一次缓存并重试。
func (c *discoveryApplyCache) Apply(
	ctx context.Context,
	restCfg *rest.Config,
	rawYAML string,
	defaultNamespace string,
	dryRun bool,
) (ApplyYAMLResult, error) {
	return c.ApplyWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, nil)
}

// ApplyWithValidator 在预解析全部 RESTMapping 后通过 validator 逐一校验权限与范围，全部通过后才执行 Apply。
func (c *discoveryApplyCache) ApplyWithValidator(
	ctx context.Context,
	restCfg *rest.Config,
	rawYAML string,
	defaultNamespace string,
	dryRun bool,
	validator ApplyObjectValidator,
) (ApplyYAMLResult, error) {
	if restCfg == nil {
		return ApplyYAMLResult{}, errors.New("kubernetes rest config is nil")
	}
	objs, err := ParseMultiDocYAML(rawYAML)
	if err != nil {
		return ApplyYAMLResult{}, err
	}
	dynClient, mapper, err := c.getOrBuild(restCfg, false)
	if err != nil {
		return ApplyYAMLResult{}, err
	}
	res, err := applyUnstructuredObjects(ctx, dynClient, mapper, objs, defaultNamespace, dryRun, validator)
	if err != nil && apimeta.IsNoMatchError(err) {
		dynClient, mapper, refreshErr := c.getOrBuild(restCfg, true)
		if refreshErr == nil {
			return applyUnstructuredObjects(ctx, dynClient, mapper, objs, defaultNamespace, dryRun, validator)
		}
	}
	return res, err
}

// ApplyMultiDocYAML 使用 Kubernetes Server-Side Apply 执行多文档 YAML 创建/更新或 Dry-Run 预检。
func ApplyMultiDocYAML(
	ctx context.Context,
	restCfg *rest.Config,
	rawYAML string,
	defaultNamespace string,
	dryRun bool,
) (ApplyYAMLResult, error) {
	return ApplyMultiDocYAMLWithValidator(ctx, restCfg, rawYAML, defaultNamespace, dryRun, nil)
}

// ApplyMultiDocYAMLWithValidator 使用临时 Discovery 客户端执行带预检回调的多文档 YAML Apply。
func ApplyMultiDocYAMLWithValidator(
	ctx context.Context,
	restCfg *rest.Config,
	rawYAML string,
	defaultNamespace string,
	dryRun bool,
	validator ApplyObjectValidator,
) (ApplyYAMLResult, error) {
	if restCfg == nil {
		return ApplyYAMLResult{}, errors.New("kubernetes rest config is nil")
	}
	objs, err := ParseMultiDocYAML(rawYAML)
	if err != nil {
		return ApplyYAMLResult{}, err
	}

	discoClient, err := discovery.NewDiscoveryClientForConfig(restCfg)
	if err != nil {
		return ApplyYAMLResult{}, err
	}
	groupResources, err := restmapper.GetAPIGroupResources(discoClient)
	if err != nil && (!discovery.IsGroupDiscoveryFailedError(err) || len(groupResources) == 0) {
		return ApplyYAMLResult{}, err
	}
	mapper := restmapper.NewDiscoveryRESTMapper(groupResources)

	dynClient, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		return ApplyYAMLResult{}, err
	}

	return applyUnstructuredObjects(ctx, dynClient, mapper, objs, defaultNamespace, dryRun, validator)
}

type resolvedApplyTarget struct {
	obj     *unstructured.Unstructured
	mapping *apimeta.RESTMapping
	ns      string
}

func applyUnstructuredObjects(
	ctx context.Context,
	dynClient dynamic.Interface,
	mapper apimeta.RESTMapper,
	objs []*unstructured.Unstructured,
	defaultNamespace string,
	dryRun bool,
	validator ApplyObjectValidator,
) (ApplyYAMLResult, error) {
	defaultNamespace = strings.TrimSpace(defaultNamespace)
	if defaultNamespace == "" || defaultNamespace == "_all" {
		defaultNamespace = "default"
	}

	// 阶段 1：在产生任何集群写入副作用之前，先解析全部文档的真实 RESTMapping 并执行权限/范围预检
	targets := make([]resolvedApplyTarget, 0, len(objs))
	for _, obj := range objs {
		gvk := obj.GroupVersionKind()
		mapping, err := mapper.RESTMapping(schema.GroupKind{Group: gvk.Group, Kind: gvk.Kind}, gvk.Version)
		if err != nil {
			return ApplyYAMLResult{DryRun: dryRun}, fmt.Errorf("%w: unknown resource %s/%s: %w", ErrInvalidYAMLPayload, gvk.GroupVersion().String(), gvk.Kind, err)
		}
		ns := strings.TrimSpace(obj.GetNamespace())
		if mapping.Scope.Name() == apimeta.RESTScopeNameNamespace {
			if ns == "" {
				ns = defaultNamespace
			}
		} else {
			ns = ""
		}
		if validator != nil {
			if err := validator(gvk, mapping, ns, obj); err != nil {
				return ApplyYAMLResult{DryRun: dryRun}, err
			}
		}
		targets = append(targets, resolvedApplyTarget{
			obj:     obj,
			mapping: mapping,
			ns:      ns,
		})
	}

	applyOpts := metav1.ApplyOptions{
		FieldManager: "aero-kube",
		Force:        true,
	}
	actionLabel := "applied"
	if dryRun {
		applyOpts.DryRun = []string{metav1.DryRunAll}
		actionLabel = "validated"
	}

	// 阶段 2：逐一清理只读字段并提交 Server-Side Apply
	items := make([]ApplyYAMLItemResult, 0, len(targets))
	for _, target := range targets {
		obj := target.obj
		mapping := target.mapping

		// 清理从实时集群复制的只读/冲突字段，避免 Server-Side Apply 触发 UID / resourceVersion / status 报错
		unstructured.RemoveNestedField(obj.Object, "metadata", "managedFields")
		unstructured.RemoveNestedField(obj.Object, "metadata", "resourceVersion")
		unstructured.RemoveNestedField(obj.Object, "metadata", "uid")
		unstructured.RemoveNestedField(obj.Object, "metadata", "creationTimestamp")
		unstructured.RemoveNestedField(obj.Object, "metadata", "generation")
		unstructured.RemoveNestedField(obj.Object, "metadata", "selfLink")
		unstructured.RemoveNestedField(obj.Object, "status")
		var dr dynamic.ResourceInterface
		if mapping.Scope.Name() == apimeta.RESTScopeNameNamespace {
			obj.SetNamespace(target.ns)
			dr = dynClient.Resource(mapping.Resource).Namespace(target.ns)
		} else {
			unstructured.RemoveNestedField(obj.Object, "metadata", "namespace")
			dr = dynClient.Resource(mapping.Resource)
		}

		applied, err := dr.Apply(ctx, obj.GetName(), obj, applyOpts)
		if err != nil {
			return ApplyYAMLResult{DryRun: dryRun, Items: items}, err
		}

		items = append(items, ApplyYAMLItemResult{
			APIVersion: applied.GetAPIVersion(),
			Kind:       applied.GetKind(),
			Namespace:  applied.GetNamespace(),
			Name:       applied.GetName(),
			Action:     actionLabel,
		})
	}

	return ApplyYAMLResult{
		DryRun: dryRun,
		Items:  items,
	}, nil
}
