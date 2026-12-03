package kubeclient

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/yaml"
)

// DeleteWorkload 删除指定工作负载（Deployment / StatefulSet / DaemonSet / Job / CronJob）。
func DeleteWorkload(ctx context.Context, client kubernetes.Interface, kind WorkloadKind, namespace, name string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	policy := metav1.DeletePropagationBackground
	opts := metav1.DeleteOptions{PropagationPolicy: &policy}
	switch kind {
	case WorkloadKindDeployments:
		return client.AppsV1().Deployments(namespace).Delete(ctx, name, opts)
	case WorkloadKindStatefulSets:
		return client.AppsV1().StatefulSets(namespace).Delete(ctx, name, opts)
	case WorkloadKindDaemonSets:
		return client.AppsV1().DaemonSets(namespace).Delete(ctx, name, opts)
	case WorkloadKindJobs:
		return client.BatchV1().Jobs(namespace).Delete(ctx, name, opts)
	case WorkloadKindCronJobs:
		return client.BatchV1().CronJobs(namespace).Delete(ctx, name, opts)
	default:
		return fmt.Errorf("%w: %q", ErrInvalidWorkloadKind, kind)
	}
}

// DeleteService 删除指定命名空间下的 Service。
func DeleteService(ctx context.Context, client kubernetes.Interface, namespace, name string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	return client.CoreV1().Services(namespace).Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// DeleteIngress 删除指定命名空间下的 Ingress。
func DeleteIngress(ctx context.Context, client kubernetes.Interface, namespace, name string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	return client.NetworkingV1().Ingresses(namespace).Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// DeleteConfigMap 删除指定命名空间下的 ConfigMap。
func DeleteConfigMap(ctx context.Context, client kubernetes.Interface, namespace, name string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	return client.CoreV1().ConfigMaps(namespace).Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// DeleteSecret 删除指定命名空间下的 Secret。
func DeleteSecret(ctx context.Context, client kubernetes.Interface, namespace, name string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	return client.CoreV1().Secrets(namespace).Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// DeletePVC 删除指定命名空间下的 PersistentVolumeClaim。
func DeletePVC(ctx context.Context, client kubernetes.Interface, namespace, name string) error {
	if err := ValidateNamespaceName(namespace); err != nil {
		return err
	}
	return client.CoreV1().PersistentVolumeClaims(namespace).Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// DeleteStorageClass 删除集群级 StorageClass。
func DeleteStorageClass(ctx context.Context, client kubernetes.Interface, name string) error {
	return client.StorageV1().StorageClasses().Delete(ctx, strings.TrimSpace(name), metav1.DeleteOptions{})
}

// ApplyServiceYAML 严格校验并更新 Service YAML。
func ApplyServiceYAML(ctx context.Context, client kubernetes.Interface, namespace, name, rawYAML string) (ServiceDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return ServiceDetail{}, err
	}
	name = strings.TrimSpace(name)
	var obj corev1.Service
	if err := yaml.UnmarshalStrict([]byte(strings.TrimSpace(rawYAML)), &obj); err != nil {
		return ServiceDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(obj.Kind, "Service", obj.Name, obj.Namespace, name, namespace); err != nil {
		return ServiceDetail{}, err
	}
	obj.Namespace = namespace
	obj.ManagedFields = nil
	if obj.ResourceVersion == "" || obj.Spec.ClusterIP == "" || len(obj.Spec.ClusterIPs) == 0 {
		cur, err := client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return ServiceDetail{}, err
		}
		if obj.ResourceVersion == "" {
			obj.ResourceVersion = cur.ResourceVersion
		}
		if obj.Spec.ClusterIP == "" {
			obj.Spec.ClusterIP = cur.Spec.ClusterIP
		}
		if len(obj.Spec.ClusterIPs) == 0 && len(cur.Spec.ClusterIPs) > 0 {
			obj.Spec.ClusterIPs = append([]string(nil), cur.Spec.ClusterIPs...)
		}
	}
	if _, err := client.CoreV1().Services(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
		return ServiceDetail{}, err
	}
	return GetService(ctx, client, namespace, name)
}

// ApplyIngressYAML 严格校验并更新 Ingress YAML。
func ApplyIngressYAML(ctx context.Context, client kubernetes.Interface, namespace, name, rawYAML string) (IngressDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return IngressDetail{}, err
	}
	name = strings.TrimSpace(name)
	var obj networkingv1.Ingress
	if err := yaml.UnmarshalStrict([]byte(strings.TrimSpace(rawYAML)), &obj); err != nil {
		return IngressDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(obj.Kind, "Ingress", obj.Name, obj.Namespace, name, namespace); err != nil {
		return IngressDetail{}, err
	}
	obj.Namespace = namespace
	obj.ManagedFields = nil
	if obj.ResourceVersion == "" {
		cur, err := client.NetworkingV1().Ingresses(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return IngressDetail{}, err
		}
		obj.ResourceVersion = cur.ResourceVersion
	}
	if _, err := client.NetworkingV1().Ingresses(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
		return IngressDetail{}, err
	}
	return GetIngress(ctx, client, namespace, name)
}

// ApplyConfigMapYAML 严格校验并更新 ConfigMap YAML。
func ApplyConfigMapYAML(ctx context.Context, client kubernetes.Interface, namespace, name, rawYAML string) (ConfigMapDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return ConfigMapDetail{}, err
	}
	name = strings.TrimSpace(name)
	var obj corev1.ConfigMap
	if err := yaml.UnmarshalStrict([]byte(strings.TrimSpace(rawYAML)), &obj); err != nil {
		return ConfigMapDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(obj.Kind, "ConfigMap", obj.Name, obj.Namespace, name, namespace); err != nil {
		return ConfigMapDetail{}, err
	}
	obj.Namespace = namespace
	obj.ManagedFields = nil
	if obj.ResourceVersion == "" {
		cur, err := client.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return ConfigMapDetail{}, err
		}
		obj.ResourceVersion = cur.ResourceVersion
	}
	if _, err := client.CoreV1().ConfigMaps(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
		return ConfigMapDetail{}, err
	}
	return GetConfigMap(ctx, client, namespace, name)
}

// ApplySecretYAML 严格校验并更新 Secret YAML。
// 若提交的 YAML 基于脱敏预览编辑（包含 "***REDACTED***" 占位符），自动保留集群中原 Secret 字节，避免覆盖生产密钥。
func ApplySecretYAML(ctx context.Context, client kubernetes.Interface, namespace, name, rawYAML string) (SecretDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return SecretDetail{}, err
	}
	name = strings.TrimSpace(name)
	var obj corev1.Secret
	if err := yaml.UnmarshalStrict([]byte(strings.TrimSpace(rawYAML)), &obj); err != nil {
		return SecretDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(obj.Kind, "Secret", obj.Name, obj.Namespace, name, namespace); err != nil {
		return SecretDetail{}, err
	}
	obj.Namespace = namespace
	obj.ManagedFields = nil

	cur, getErr := client.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if getErr != nil {
		// 严禁在 Get 失败时继续 Update，否则脱敏占位符 "***REDACTED***" 会直接覆盖生产 Secret 明文
		return SecretDetail{}, getErr
	}
	if cur != nil {
		if obj.ResourceVersion == "" {
			obj.ResourceVersion = cur.ResourceVersion
		}
		if len(obj.StringData) > 0 {
			for k, v := range obj.StringData {
				if v == secretRedactedValue {
					if orig, ok := cur.Data[k]; ok {
						if obj.Data == nil {
							obj.Data = make(map[string][]byte)
						}
						obj.Data[k] = append([]byte(nil), orig...)
						delete(obj.StringData, k)
					} else {
						return SecretDetail{}, fmt.Errorf("%w: secret key %q contains redacted placeholder without existing value", ErrInvalidYAMLPayload, k)
					}
				}
			}
		}
		if len(obj.Data) > 0 {
			for k, v := range obj.Data {
				if string(v) == secretRedactedValue {
					if orig, ok := cur.Data[k]; ok {
						obj.Data[k] = append([]byte(nil), orig...)
					} else {
						return SecretDetail{}, fmt.Errorf("%w: secret key %q contains redacted placeholder without existing value", ErrInvalidYAMLPayload, k)
					}
				}
			}
		}
		if obj.Annotations != nil && obj.Annotations["kubectl.kubernetes.io/last-applied-configuration"] == secretRedactedValue {
			if cur.Annotations != nil {
				if origAnn, ok := cur.Annotations["kubectl.kubernetes.io/last-applied-configuration"]; ok {
					obj.Annotations["kubectl.kubernetes.io/last-applied-configuration"] = origAnn
				} else {
					delete(obj.Annotations, "kubectl.kubernetes.io/last-applied-configuration")
				}
			} else {
				delete(obj.Annotations, "kubectl.kubernetes.io/last-applied-configuration")
			}
		}
	}
	if _, err := client.CoreV1().Secrets(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
		return SecretDetail{}, err
	}
	return GetSecretMasked(ctx, client, namespace, name)
}

// ApplyPVCYAML 严格校验并更新 PVC YAML。
func ApplyPVCYAML(ctx context.Context, client kubernetes.Interface, namespace, name, rawYAML string) (PVCDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return PVCDetail{}, err
	}
	name = strings.TrimSpace(name)
	var obj corev1.PersistentVolumeClaim
	if err := yaml.UnmarshalStrict([]byte(strings.TrimSpace(rawYAML)), &obj); err != nil {
		return PVCDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(obj.Kind, "PersistentVolumeClaim", obj.Name, obj.Namespace, name, namespace); err != nil {
		return PVCDetail{}, err
	}
	obj.Namespace = namespace
	obj.ManagedFields = nil
	if obj.ResourceVersion == "" {
		cur, err := client.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return PVCDetail{}, err
		}
		obj.ResourceVersion = cur.ResourceVersion
	}
	if _, err := client.CoreV1().PersistentVolumeClaims(namespace).Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
		return PVCDetail{}, err
	}
	return GetPVC(ctx, client, namespace, name)
}

// ApplyStorageClassYAML 严格校验并更新 StorageClass YAML。
func ApplyStorageClassYAML(ctx context.Context, client kubernetes.Interface, name, rawYAML string) (StorageClassDetail, error) {
	name = strings.TrimSpace(name)
	var obj storagev1.StorageClass
	if err := yaml.UnmarshalStrict([]byte(strings.TrimSpace(rawYAML)), &obj); err != nil {
		return StorageClassDetail{}, fmt.Errorf("%w: %w", ErrInvalidYAMLPayload, err)
	}
	if err := verifyTargetIdentity(obj.Kind, "StorageClass", obj.Name, obj.Namespace, name, ""); err != nil {
		return StorageClassDetail{}, err
	}
	obj.ManagedFields = nil
	if obj.ResourceVersion == "" {
		cur, err := client.StorageV1().StorageClasses().Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return StorageClassDetail{}, err
		}
		obj.ResourceVersion = cur.ResourceVersion
	}
	if _, err := client.StorageV1().StorageClasses().Update(ctx, &obj, metav1.UpdateOptions{}); err != nil {
		return StorageClassDetail{}, err
	}
	return GetStorageClass(ctx, client, name)
}

// UpdateConfigMapData 可视化替换 ConfigMap 的字符串键值对（使用 RetryOnConflict）。
func UpdateConfigMapData(ctx context.Context, client kubernetes.Interface, namespace, name string, data map[string]string) (ConfigMapDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return ConfigMapDetail{}, err
	}
	name = strings.TrimSpace(name)
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		cm, err := client.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		updated := cm.DeepCopy()
		clean := make(map[string]string, len(data))
		for k, v := range data {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			clean[k] = v
		}
		updated.Data = clean
		_, err = client.CoreV1().ConfigMaps(namespace).Update(ctx, updated, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return ConfigMapDetail{}, err
	}
	return GetConfigMap(ctx, client, namespace, name)
}

// UpdateSecretData 可视化更新 Secret 的明文键值对（服务端编码为字节写入 Data，使用 RetryOnConflict）。
func UpdateSecretData(ctx context.Context, client kubernetes.Interface, namespace, name string, data map[string]string) (SecretDetail, error) {
	if err := ValidateNamespaceName(namespace); err != nil {
		return SecretDetail{}, err
	}
	name = strings.TrimSpace(name)
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		sec, err := client.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		updated := sec.DeepCopy()
		nextData := make(map[string][]byte, len(data))
		for k, v := range data {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			// 保护二进制或脱敏占位符，避免可视化编辑把原二进制密钥覆盖成占位文本
			if orig, exists := sec.Data[k]; exists &&
				(v == secretRedactedValue || (strings.HasPrefix(v, "<binary ") && strings.HasSuffix(v, " bytes>"))) {
				nextData[k] = append([]byte(nil), orig...)
				continue
			}
			nextData[k] = []byte(v)
		}
		updated.Data = nextData
		updated.StringData = nil
		_, err = client.CoreV1().Secrets(namespace).Update(ctx, updated, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return SecretDetail{}, err
	}
	return GetSecretMasked(ctx, client, namespace, name)
}
