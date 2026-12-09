package kubeclient

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/restmapper"
	"sigs.k8s.io/yaml"
)

const (
	helmReleaseSecretType      = corev1.SecretType("helm.sh/release.v1")
	helmReleaseNamePrefix      = "sh.helm.release.v1."
	maxHelmReleaseDecodedBytes = 32 << 20 // 32 MiB
)

// ErrHelmRevisionNotFound 表示目标 Helm Release 或历史版本不存在。
var ErrHelmRevisionNotFound = errors.New("helm release revision not found")

type (
	helmRawRelease struct {
		Name      string         `json:"name"`
		Namespace string         `json:"namespace"`
		Version   int            `json:"version"`
		Manifest  string         `json:"manifest"`
		Config    map[string]any `json:"config,omitempty"`
		Info      *helmRawInfo   `json:"info,omitempty"`
		Chart     *helmRawChart  `json:"chart,omitempty"`
	}
	helmRawInfo struct {
		FirstDeployed time.Time `json:"first_deployed,omitempty"`
		LastDeployed  time.Time `json:"last_deployed,omitempty"`
		Deleted       time.Time `json:"deleted,omitempty"`
		Description   string    `json:"description,omitempty"`
		Status        string    `json:"status,omitempty"`
		Notes         string    `json:"notes,omitempty"`
	}
	helmRawChart struct {
		Metadata *helmRawChartMeta `json:"metadata,omitempty"`
		Values   map[string]any    `json:"values,omitempty"`
	}
	helmRawChartMeta struct {
		Name        string `json:"name,omitempty"`
		Version     string `json:"version,omitempty"`
		AppVersion  string `json:"appVersion,omitempty"`
		Description string `json:"description,omitempty"`
	}
	helmReleaseRecord struct {
		rel         helmRawRelease
		storageType string // "secret" or "configmap"
		objectName  string
		secret      *corev1.Secret
		configMap   *corev1.ConfigMap
	}

	// HelmReleaseResourceRef 描述 Helm Release Manifest 中包含的单个 Kubernetes 资源引用。
	HelmReleaseResourceRef struct {
		APIVersion string `json:"api_version"`
		Kind       string `json:"kind"`
		Namespace  string `json:"namespace,omitempty"`
		Name       string `json:"name"`
	}
	// HelmReleaseSummary 表示 Helm Release 列表项。
	HelmReleaseSummary struct {
		Name         string    `json:"name"`
		Namespace    string    `json:"namespace"`
		Revision     int       `json:"revision"`
		Status       string    `json:"status"`
		Chart        string    `json:"chart"`
		ChartVersion string    `json:"chart_version"`
		AppVersion   string    `json:"app_version,omitempty"`
		Description  string    `json:"description,omitempty"`
		Updated      time.Time `json:"updated"`
		StorageType  string    `json:"storage_type"`
	}
	// HelmReleaseRevisionItem 表示 Helm Release 的单个历史版本记录。
	HelmReleaseRevisionItem struct {
		Revision     int       `json:"revision"`
		Status       string    `json:"status"`
		Chart        string    `json:"chart"`
		ChartVersion string    `json:"chart_version"`
		AppVersion   string    `json:"app_version,omitempty"`
		Description  string    `json:"description,omitempty"`
		Updated      time.Time `json:"updated"`
		StorageType  string    `json:"storage_type"`
	}
	// HelmReleaseDetail 表示单个 Helm Release 的完整详情、Values 与 Manifest。
	HelmReleaseDetail struct {
		HelmReleaseSummary
		FirstDeployed     *time.Time               `json:"first_deployed,omitempty"`
		Notes             string                   `json:"notes,omitempty"`
		ValuesYAML        string                   `json:"values_yaml"`
		DefaultValuesYAML string                   `json:"default_values_yaml,omitempty"`
		Manifest          string                   `json:"manifest"`
		Resources         []HelmReleaseResourceRef `json:"resources"`
		HistoryCount      int                      `json:"history_count"`
	}
	// HelmTargetValidator 在 Helm Rollback/Uninstall 变更集群资源前对 Manifest 中的每个目标资源执行权限与范围预检。
	HelmTargetValidator func(gvk schema.GroupVersionKind, namespace string, clusterScoped bool) error
)

func decodeHelmReleasePayload(raw []byte) (helmRawRelease, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return helmRawRelease{}, errors.New("empty helm release payload")
	}
	payload := trimmed
	// Helm v3 stores base64(gzip(json)) inside Secret.Data["release"] / ConfigMap.Data["release"].
	if len(payload) < 2 || payload[0] != 0x1f || payload[1] != 0x8b {
		decoded, err := base64.StdEncoding.DecodeString(string(trimmed))
		if err != nil {
			return helmRawRelease{}, fmt.Errorf("decode helm release base64: %w", err)
		}
		payload = decoded
	}
	if len(payload) >= 2 && payload[0] == 0x1f && payload[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(payload))
		if err != nil {
			return helmRawRelease{}, fmt.Errorf("open helm release gzip: %w", err)
		}
		defer func() { _ = gz.Close() }()
		plain, err := io.ReadAll(io.LimitReader(gz, maxHelmReleaseDecodedBytes+1))
		if err != nil {
			return helmRawRelease{}, fmt.Errorf("decompress helm release gzip: %w", err)
		}
		if int64(len(plain)) > maxHelmReleaseDecodedBytes {
			return helmRawRelease{}, errors.New("helm release payload exceeds maximum allowed size")
		}
		payload = plain
	}
	var rel helmRawRelease
	if err := json.Unmarshal(payload, &rel); err != nil {
		return helmRawRelease{}, fmt.Errorf("unmarshal helm release json: %w", err)
	}
	return rel, nil
}

func encodeHelmReleasePayload(rel helmRawRelease) ([]byte, error) {
	jsonBytes, err := json.Marshal(rel)
	if err != nil {
		return nil, fmt.Errorf("marshal helm release json: %w", err)
	}
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(jsonBytes); err != nil {
		return nil, fmt.Errorf("compress helm release: %w", err)
	}
	if err := gz.Close(); err != nil {
		return nil, fmt.Errorf("close helm release gzip: %w", err)
	}
	return []byte(base64.StdEncoding.EncodeToString(gzBuf.Bytes())), nil
}

func isHelmReleaseObject(name, ownerLabel string, secretType corev1.SecretType) bool {
	return secretType == helmReleaseSecretType || strings.HasPrefix(name, helmReleaseNamePrefix) || strings.EqualFold(ownerLabel, "helm")
}

func loadHelmReleaseRecords(ctx context.Context, c kubernetes.Interface, ns string) ([]helmReleaseRecord, error) {
	targetNS, err := resolveListNamespace(ns)
	if err != nil {
		return nil, err
	}
	var (
		secrets *corev1.SecretList
		cms     *corev1.ConfigMapList
		sErr    error
		cmErr   error
	)
	runParallel(
		func() { secrets, sErr = c.CoreV1().Secrets(targetNS).List(ctx, metav1.ListOptions{}) },
		func() { cms, cmErr = c.CoreV1().ConfigMaps(targetNS).List(ctx, metav1.ListOptions{}) },
	)
	if sErr != nil && cmErr != nil {
		return nil, cmp.Or(sErr, cmErr)
	}
	records := make([]helmReleaseRecord, 0)
	if secrets != nil {
		for i := range secrets.Items {
			s := &secrets.Items[i]
			if !isHelmReleaseObject(s.Name, s.Labels["owner"], s.Type) {
				continue
			}
			raw := s.Data["release"]
			if len(raw) == 0 {
				continue
			}
			rel, decErr := decodeHelmReleasePayload(raw)
			if decErr != nil {
				continue
			}
			if rel.Namespace == "" {
				rel.Namespace = s.Namespace
			}
			records = append(records, helmReleaseRecord{
				rel:         rel,
				storageType: "secret",
				objectName:  s.Name,
				secret:      s,
			})
		}
	}
	if cms != nil {
		for i := range cms.Items {
			cm := &cms.Items[i]
			if !isHelmReleaseObject(cm.Name, cm.Labels["owner"], "") {
				continue
			}
			var raw []byte
			if v, ok := cm.Data["release"]; ok && v != "" {
				raw = []byte(v)
			} else if v, ok := cm.BinaryData["release"]; ok && len(v) > 0 {
				raw = v
			}
			if len(raw) == 0 {
				continue
			}
			rel, decErr := decodeHelmReleasePayload(raw)
			if decErr != nil {
				continue
			}
			if rel.Namespace == "" {
				rel.Namespace = cm.Namespace
			}
			records = append(records, helmReleaseRecord{
				rel:         rel,
				storageType: "configmap",
				objectName:  cm.Name,
				configMap:   cm,
			})
		}
	}
	return records, nil
}

func toHelmReleaseSummary(rec helmReleaseRecord) HelmReleaseSummary {
	rel := rec.rel
	var chartName, chartVer, appVer, status, desc string
	var updated time.Time
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		chartName = rel.Chart.Metadata.Name
		chartVer = rel.Chart.Metadata.Version
		appVer = rel.Chart.Metadata.AppVersion
	}
	if rel.Info != nil {
		status = rel.Info.Status
		desc = rel.Info.Description
		updated = cmp.Or(rel.Info.LastDeployed, rel.Info.FirstDeployed)
	}
	return HelmReleaseSummary{
		Name:         rel.Name,
		Namespace:    rel.Namespace,
		Revision:     rel.Version,
		Status:       cmp.Or(status, "unknown"),
		Chart:        chartName,
		ChartVersion: chartVer,
		AppVersion:   appVer,
		Description:  desc,
		Updated:      updated,
		StorageType:  rec.storageType,
	}
}

func parseHelmManifestDocs(manifest string) ([]*unstructured.Unstructured, error) {
	if strings.TrimSpace(manifest) == "" {
		return nil, nil
	}
	dec := k8syaml.NewYAMLOrJSONDecoder(strings.NewReader(manifest), 4096)
	docs := make([]*unstructured.Unstructured, 0)
	for {
		var raw map[string]any
		err := dec.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: invalid manifest document: %w", ErrInvalidYAMLPayload, err)
		}
		if len(raw) == 0 {
			continue
		}
		u := &unstructured.Unstructured{Object: raw}
		if strings.TrimSpace(u.GetKind()) == "" || strings.TrimSpace(u.GetName()) == "" {
			continue
		}
		docs = append(docs, u)
	}
	return docs, nil
}

func extractHelmManifestRefs(manifest string) []HelmReleaseResourceRef {
	docs, err := parseHelmManifestDocs(manifest)
	if err != nil {
		return []HelmReleaseResourceRef{}
	}
	refs := make([]HelmReleaseResourceRef, 0, len(docs))
	for _, u := range docs {
		refs = append(refs, HelmReleaseResourceRef{
			APIVersion: u.GetAPIVersion(),
			Kind:       u.GetKind(),
			Namespace:  u.GetNamespace(),
			Name:       u.GetName(),
		})
	}
	return refs
}

func filterHelmRecordsForRelease(records []helmReleaseRecord, ns, releaseName string) []helmReleaseRecord {
	releaseName = strings.TrimSpace(releaseName)
	out := make([]helmReleaseRecord, 0)
	for _, r := range records {
		if r.rel.Namespace == ns && r.rel.Name == releaseName {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b helmReleaseRecord) int {
		return cmp.Compare(b.rel.Version, a.rel.Version)
	})
	return out
}

// ListHelmReleases 列出命名空间（或 _all）下的 Helm Releases（聚合各 Release 的最新版本）。
func ListHelmReleases(ctx context.Context, c kubernetes.Interface, ns string) ([]HelmReleaseSummary, error) {
	records, err := loadHelmReleaseRecords(ctx, c, ns)
	if err != nil {
		return nil, err
	}
	latest := make(map[string]helmReleaseRecord)
	for _, r := range records {
		key := r.rel.Namespace + "/" + r.rel.Name
		if prev, ok := latest[key]; !ok || r.rel.Version > prev.rel.Version {
			latest[key] = r
		}
	}
	items := make([]HelmReleaseSummary, 0, len(latest))
	for _, r := range latest {
		items = append(items, toHelmReleaseSummary(r))
	}
	slices.SortFunc(items, func(a, b HelmReleaseSummary) int {
		return cmp.Or(b.Updated.Compare(a.Updated), cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	return items, nil
}

func buildHelmReleaseDetail(records []helmReleaseRecord) HelmReleaseDetail {
	cur := records[0]
	summary := toHelmReleaseSummary(cur)
	var firstDeployed *time.Time
	var notes string
	if cur.rel.Info != nil {
		notes = cur.rel.Info.Notes
		if !cur.rel.Info.FirstDeployed.IsZero() {
			t := cur.rel.Info.FirstDeployed
			firstDeployed = &t
		}
	}
	var valuesYAML, defaultValuesYAML string
	if len(cur.rel.Config) > 0 {
		if b, err := yaml.Marshal(cur.rel.Config); err == nil {
			valuesYAML = string(b)
		}
	}
	if cur.rel.Chart != nil && len(cur.rel.Chart.Values) > 0 {
		if b, err := yaml.Marshal(cur.rel.Chart.Values); err == nil {
			defaultValuesYAML = string(b)
		}
	}
	return HelmReleaseDetail{
		HelmReleaseSummary: summary,
		FirstDeployed:      firstDeployed,
		Notes:              notes,
		ValuesYAML:         valuesYAML,
		DefaultValuesYAML:  defaultValuesYAML,
		Manifest:           cur.rel.Manifest,
		Resources:          extractHelmManifestRefs(cur.rel.Manifest),
		HistoryCount:       len(records),
	}
}

// GetHelmRelease 获取指定 Helm Release 的最新版本详情、Values 与 Manifest。
func GetHelmRelease(ctx context.Context, c kubernetes.Interface, ns, releaseName string) (HelmReleaseDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return HelmReleaseDetail{}, err
	}
	releaseName = strings.TrimSpace(releaseName)
	if releaseName == "" {
		return HelmReleaseDetail{}, fmt.Errorf("%w: helm release name is required", ErrInvalidYAMLPayload)
	}
	records, err := loadHelmReleaseRecords(ctx, c, ns)
	if err != nil {
		return HelmReleaseDetail{}, err
	}
	matched := filterHelmRecordsForRelease(records, ns, releaseName)
	if len(matched) == 0 {
		return HelmReleaseDetail{}, apierrors.NewNotFound(corev1.Resource("secrets"), helmReleaseNamePrefix+releaseName)
	}
	return buildHelmReleaseDetail(matched), nil
}

// GetHelmReleaseHistory 获取指定 Helm Release 的全部历史版本列表（按版本号降序）。
func GetHelmReleaseHistory(ctx context.Context, c kubernetes.Interface, ns, releaseName string) ([]HelmReleaseRevisionItem, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return nil, err
	}
	releaseName = strings.TrimSpace(releaseName)
	if releaseName == "" {
		return nil, fmt.Errorf("%w: helm release name is required", ErrInvalidYAMLPayload)
	}
	records, err := loadHelmReleaseRecords(ctx, c, ns)
	if err != nil {
		return nil, err
	}
	matched := filterHelmRecordsForRelease(records, ns, releaseName)
	if len(matched) == 0 {
		return nil, apierrors.NewNotFound(corev1.Resource("secrets"), helmReleaseNamePrefix+releaseName)
	}
	history := make([]HelmReleaseRevisionItem, 0, len(matched))
	for _, r := range matched {
		s := toHelmReleaseSummary(r)
		history = append(history, HelmReleaseRevisionItem{
			Revision:     s.Revision,
			Status:       s.Status,
			Chart:        s.Chart,
			ChartVersion: s.ChartVersion,
			AppVersion:   s.AppVersion,
			Description:  s.Description,
			Updated:      s.Updated,
			StorageType:  s.StorageType,
		})
	}
	return history, nil
}

func resolveHelmRESTMapper(c kubernetes.Interface, mapper apimeta.RESTMapper) (apimeta.RESTMapper, error) {
	if mapper != nil {
		return mapper, nil
	}
	gr, err := restmapper.GetAPIGroupResources(c.Discovery())
	if err != nil {
		return nil, err
	}
	return restmapper.NewDiscoveryRESTMapper(gr), nil
}

var knownClusterScopedKinds = map[string]bool{
	"clusterrole":                    true,
	"clusterrolebinding":             true,
	"persistentvolume":               true,
	"storageclass":                   true,
	"csidriver":                      true,
	"ingressclass":                   true,
	"priorityclass":                  true,
	"runtimeclass":                   true,
	"node":                           true,
	"namespace":                      true,
	"customresourcedefinition":       true,
	"mutatingwebhookconfiguration":   true,
	"validatingwebhookconfiguration": true,
	"volumesnapshotclass":            true,
	"gatewayclass":                   true,
	"apiservice":                     true,
	"clusterissuer":                  true,
}

func guessHelmResourcePlural(kind string) string {
	lower := strings.ToLower(strings.TrimSpace(kind))
	switch {
	case lower == "endpoints":
		return "endpoints"
	case strings.HasSuffix(lower, "s") || strings.HasSuffix(lower, "x") || strings.HasSuffix(lower, "ch") || strings.HasSuffix(lower, "sh"):
		return lower + "es"
	case strings.HasSuffix(lower, "y") && len(lower) > 1 && !strings.ContainsRune("aeiou", rune(lower[len(lower)-2])):
		return strings.TrimSuffix(lower, "y") + "ies"
	default:
		return lower + "s"
	}
}

func resolveHelmTarget(mapper apimeta.RESTMapper, defaultNS string, obj *unstructured.Unstructured) (schema.GroupVersionResource, string, bool) {
	gvk := obj.GroupVersionKind()
	if mapper != nil {
		if mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version); err == nil && mapping != nil {
			if mapping.Scope.Name() == apimeta.RESTScopeNameNamespace {
				targetNS := cmp.Or(strings.TrimSpace(obj.GetNamespace()), defaultNS)
				return mapping.Resource, targetNS, false
			}
			return mapping.Resource, "", true
		}
	}
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: guessHelmResourcePlural(gvk.Kind)}
	if knownClusterScopedKinds[strings.ToLower(strings.TrimSpace(gvk.Kind))] {
		return gvr, "", true
	}
	targetNS := cmp.Or(strings.TrimSpace(obj.GetNamespace()), defaultNS)
	return gvr, targetNS, targetNS == ""
}

func helmResourceInterface(dyn dynamic.Interface, mapper apimeta.RESTMapper, defaultNS string, obj *unstructured.Unstructured) (dynamic.ResourceInterface, string, bool, error) {
	gvr, targetNS, clusterScoped := resolveHelmTarget(mapper, defaultNS, obj)
	if !clusterScoped && targetNS != "" {
		obj.SetNamespace(targetNS)
		return dyn.Resource(gvr).Namespace(targetNS), targetNS, false, nil
	}
	unstructured.RemoveNestedField(obj.Object, "metadata", "namespace")
	return dyn.Resource(gvr), "", clusterScoped, nil
}

func validateHelmManifestDocs(c kubernetes.Interface, mapper apimeta.RESTMapper, defaultNS string, docs []*unstructured.Unstructured, validators []HelmTargetValidator) error {
	var active []HelmTargetValidator
	for _, v := range validators {
		if v != nil {
			active = append(active, v)
		}
	}
	if len(active) == 0 || len(docs) == 0 {
		return nil
	}
	rm, err := resolveHelmRESTMapper(c, mapper)
	if err != nil {
		return err
	}
	for _, doc := range docs {
		_, targetNS, clusterScoped := resolveHelmTarget(rm, defaultNS, doc)
		gvk := doc.GroupVersionKind()
		for _, v := range active {
			if err := v(gvk, targetNS, clusterScoped); err != nil {
				return err
			}
		}
	}
	return nil
}

func preserveServiceImmutableFields(doc, cur *unstructured.Unstructured) {
	if doc == nil || cur == nil {
		return
	}
	if doc.GetKind() != "Service" || doc.GroupVersionKind().Group != "" {
		return
	}
	if curIP, ok, _ := unstructured.NestedString(cur.Object, "spec", "clusterIP"); ok && curIP != "" {
		if docIP, _, _ := unstructured.NestedString(doc.Object, "spec", "clusterIP"); docIP == "" {
			_ = unstructured.SetNestedField(doc.Object, curIP, "spec", "clusterIP")
		}
	}
	if curIPs, ok, _ := unstructured.NestedStringSlice(cur.Object, "spec", "clusterIPs"); ok && len(curIPs) > 0 {
		if docIPs, _, _ := unstructured.NestedStringSlice(doc.Object, "spec", "clusterIPs"); len(docIPs) == 0 {
			_ = unstructured.SetNestedStringSlice(doc.Object, curIPs, "spec", "clusterIPs")
		}
	}
	if curHCNP, ok, _ := unstructured.NestedInt64(cur.Object, "spec", "healthCheckNodePort"); ok && curHCNP > 0 {
		if docHCNP, _, _ := unstructured.NestedInt64(doc.Object, "spec", "healthCheckNodePort"); docHCNP == 0 {
			_ = unstructured.SetNestedField(doc.Object, curHCNP, "spec", "healthCheckNodePort")
		}
	}
}

func applyHelmManifestDocs(ctx context.Context, c kubernetes.Interface, dyn dynamic.Interface, mapper apimeta.RESTMapper, defaultNS string, docs []*unstructured.Unstructured) error {
	if len(docs) == 0 {
		return nil
	}
	if dyn == nil {
		return errors.New("dynamic client is nil")
	}
	rm, err := resolveHelmRESTMapper(c, mapper)
	if err != nil {
		return err
	}
	for _, doc := range docs {
		ri, _, _, err := helmResourceInterface(dyn, rm, defaultNS, doc)
		if err != nil {
			return err
		}
		doc.SetManagedFields(nil)
		cur, getErr := ri.Get(ctx, doc.GetName(), metav1.GetOptions{})
		if apierrors.IsNotFound(getErr) {
			if _, crErr := ri.Create(ctx, doc, metav1.CreateOptions{}); crErr != nil {
				return crErr
			}
			continue
		}
		if getErr != nil {
			return getErr
		}
		preserveServiceImmutableFields(doc, cur)
		doc.SetResourceVersion(cur.GetResourceVersion())
		if _, upErr := ri.Update(ctx, doc, metav1.UpdateOptions{}); upErr != nil {
			return upErr
		}
	}
	return nil
}

// RollbackHelmRelease 回滚 Helm Release 到指定版本（targetRevision <= 0 时回滚到上一版本），重新应用目标 Manifest 并写入新版本 Release 记录。
func RollbackHelmRelease(ctx context.Context, c kubernetes.Interface, dyn dynamic.Interface, mapper apimeta.RESTMapper, ns, releaseName string, targetRevision int, validators ...HelmTargetValidator) (HelmReleaseDetail, error) {
	if err := ValidateNamespaceName(ns); err != nil {
		return HelmReleaseDetail{}, err
	}
	releaseName = strings.TrimSpace(releaseName)
	if releaseName == "" {
		return HelmReleaseDetail{}, fmt.Errorf("%w: helm release name is required", ErrInvalidYAMLPayload)
	}
	records, err := loadHelmReleaseRecords(ctx, c, ns)
	if err != nil {
		return HelmReleaseDetail{}, err
	}
	matched := filterHelmRecordsForRelease(records, ns, releaseName)
	if len(matched) == 0 {
		return HelmReleaseDetail{}, apierrors.NewNotFound(corev1.Resource("secrets"), helmReleaseNamePrefix+releaseName)
	}
	current := matched[0]
	var target *helmReleaseRecord
	if targetRevision <= 0 {
		if len(matched) < 2 {
			return HelmReleaseDetail{}, ErrHelmRevisionNotFound
		}
		target = &matched[1]
	} else {
		for i := range matched {
			if matched[i].rel.Version == targetRevision {
				target = &matched[i]
				break
			}
		}
	}
	if target == nil {
		return HelmReleaseDetail{}, ErrHelmRevisionNotFound
	}
	docs, err := parseHelmManifestDocs(target.rel.Manifest)
	if err != nil {
		return HelmReleaseDetail{}, err
	}
	if err := validateHelmManifestDocs(c, mapper, ns, docs, validators); err != nil {
		return HelmReleaseDetail{}, err
	}
	if err := applyHelmManifestDocs(ctx, c, dyn, mapper, ns, docs); err != nil {
		return HelmReleaseDetail{}, err
	}

	// Mark current release record as superseded
	if current.rel.Info == nil {
		current.rel.Info = &helmRawInfo{}
	}
	current.rel.Info.Status = "superseded"
	if encodedCur, err := encodeHelmReleasePayload(current.rel); err == nil {
		switch current.storageType {
		case "secret":
			if current.secret != nil {
				cp := current.secret.DeepCopy()
				if cp.Labels == nil {
					cp.Labels = map[string]string{}
				}
				cp.Labels["status"] = "superseded"
				if cp.Data == nil {
					cp.Data = map[string][]byte{}
				}
				cp.Data["release"] = encodedCur
				_, _ = c.CoreV1().Secrets(ns).Update(ctx, cp, metav1.UpdateOptions{})
			}
		case "configmap":
			if current.configMap != nil {
				cp := current.configMap.DeepCopy()
				if cp.Labels == nil {
					cp.Labels = map[string]string{}
				}
				cp.Labels["status"] = "superseded"
				if cp.Data == nil {
					cp.Data = map[string]string{}
				}
				cp.Data["release"] = string(encodedCur)
				_, _ = c.CoreV1().ConfigMaps(ns).Update(ctx, cp, metav1.UpdateOptions{})
			}
		}
	}

	now := time.Now().UTC()
	nextVer := current.rel.Version + 1
	var firstDeployed time.Time
	if target.rel.Info != nil && !target.rel.Info.FirstDeployed.IsZero() {
		firstDeployed = target.rel.Info.FirstDeployed
	} else if current.rel.Info != nil {
		firstDeployed = current.rel.Info.FirstDeployed
	}
	var notes string
	if target.rel.Info != nil {
		notes = target.rel.Info.Notes
	}
	nextRel := helmRawRelease{
		Name:      releaseName,
		Namespace: ns,
		Version:   nextVer,
		Manifest:  target.rel.Manifest,
		Config:    target.rel.Config,
		Chart:     target.rel.Chart,
		Info: &helmRawInfo{
			FirstDeployed: firstDeployed,
			LastDeployed:  now,
			Description:   fmt.Sprintf("Rollback to %d", target.rel.Version),
			Status:        "deployed",
			Notes:         notes,
		},
	}
	encodedNext, err := encodeHelmReleasePayload(nextRel)
	if err != nil {
		return HelmReleaseDetail{}, err
	}
	objName := fmt.Sprintf("%s%s.v%d", helmReleaseNamePrefix, releaseName, nextVer)
	lbls := map[string]string{
		"owner":      "helm",
		"name":       releaseName,
		"version":    strconv.Itoa(nextVer),
		"status":     "deployed",
		"modifiedAt": strconv.FormatInt(now.Unix(), 10),
	}
	if current.storageType == "configmap" {
		cm := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: objName, Namespace: ns, Labels: lbls},
			Data:       map[string]string{"release": string(encodedNext)},
		}
		if _, err := c.CoreV1().ConfigMaps(ns).Create(ctx, cm, metav1.CreateOptions{}); err != nil {
			return HelmReleaseDetail{}, err
		}
	} else {
		sec := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: objName, Namespace: ns, Labels: lbls},
			Type:       helmReleaseSecretType,
			Data:       map[string][]byte{"release": encodedNext},
		}
		if _, err := c.CoreV1().Secrets(ns).Create(ctx, sec, metav1.CreateOptions{}); err != nil {
			return HelmReleaseDetail{}, err
		}
	}
	return GetHelmRelease(ctx, c, ns, releaseName)
}

// UninstallHelmRelease 卸载 Helm Release：清理 Manifest 中的资源对象并删除全部关联的 Release Secret/ConfigMap。
func UninstallHelmRelease(ctx context.Context, c kubernetes.Interface, dyn dynamic.Interface, mapper apimeta.RESTMapper, ns, releaseName string, validators ...HelmTargetValidator) error {
	if err := ValidateNamespaceName(ns); err != nil {
		return err
	}
	releaseName = strings.TrimSpace(releaseName)
	if releaseName == "" {
		return fmt.Errorf("%w: helm release name is required", ErrInvalidYAMLPayload)
	}
	records, err := loadHelmReleaseRecords(ctx, c, ns)
	if err != nil {
		return err
	}
	matched := filterHelmRecordsForRelease(records, ns, releaseName)
	if len(matched) == 0 {
		return apierrors.NewNotFound(corev1.Resource("secrets"), helmReleaseNamePrefix+releaseName)
	}
	manifest := matched[0].rel.Manifest
	if strings.TrimSpace(manifest) != "" {
		docs, err := parseHelmManifestDocs(manifest)
		if err != nil {
			return err
		}
		if err := validateHelmManifestDocs(c, mapper, ns, docs, validators); err != nil {
			return err
		}
		if len(docs) > 0 && dyn != nil {
			rm, err := resolveHelmRESTMapper(c, mapper)
			if err != nil {
				return err
			}
			// Delete in reverse order of creation
			for i := len(docs) - 1; i >= 0; i-- {
				ri, _, _, err := helmResourceInterface(dyn, rm, ns, docs[i])
				if err != nil {
					return err
				}
				if delErr := ri.Delete(ctx, docs[i].GetName(), metav1.DeleteOptions{}); delErr != nil && !apierrors.IsNotFound(delErr) {
					return delErr
				}
			}
		}
	}
	for _, r := range matched {
		switch r.storageType {
		case "secret":
			if delErr := c.CoreV1().Secrets(ns).Delete(ctx, r.objectName, metav1.DeleteOptions{}); delErr != nil && !apierrors.IsNotFound(delErr) {
				return delErr
			}
		case "configmap":
			if delErr := c.CoreV1().ConfigMaps(ns).Delete(ctx, r.objectName, metav1.DeleteOptions{}); delErr != nil && !apierrors.IsNotFound(delErr) {
				return delErr
			}
		}
	}
	return nil
}
