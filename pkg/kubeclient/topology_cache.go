package kubeclient

import (
	"context"
	"sync"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
)

const maxCRDTopoClusterScopedTotalItems = 10000

// topoReader 为拓扑构建提供统一的缓存优先读取与 APIServer 分页回退能力。
type topoReader struct {
	client      kubernetes.Interface
	cache       *ClusterCache
	mu          sync.Mutex
	prewarmDone map[CacheResource]bool
}

func newTopoReader(client kubernetes.Interface, clusterCache *ClusterCache) *topoReader {
	return &topoReader{
		client:      client,
		cache:       clusterCache,
		prewarmDone: make(map[CacheResource]bool),
	}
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

func (r *topoReader) canReadCache(ctx context.Context, namespace string, res CacheResource) bool {
	if r == nil || r.cache == nil {
		return false
	}
	if r.cache.isStale(namespace, res) {
		return false
	}
	if r.cache.hasSynced(res) {
		return true
	}
	r.mu.Lock()
	alreadyTried := r.prewarmDone[res]
	if !alreadyTried {
		r.prewarmDone[res] = true
	}
	r.mu.Unlock()
	if alreadyTried {
		return false
	}
	return r.cache.EnsureSynced(ctx, res) == nil
}

func (r *topoReader) getDeployment(ctx context.Context, namespace, name string) (*appsv1.Deployment, error) {
	if r.canReadCache(ctx, namespace, CacheResourceDeployments) {
		if dep, err := r.cache.factory.Apps().V1().Deployments().Lister().Deployments(namespace).Get(name); err == nil {
			return dep, nil
		}
	}
	return r.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r *topoReader) getReplicaSet(ctx context.Context, namespace, name string) (*appsv1.ReplicaSet, error) {
	if r.canReadCache(ctx, namespace, CacheResourceReplicaSets) {
		if rs, err := r.cache.factory.Apps().V1().ReplicaSets().Lister().ReplicaSets(namespace).Get(name); err == nil {
			return rs, nil
		}
	}
	return r.client.AppsV1().ReplicaSets(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r *topoReader) getStatefulSet(ctx context.Context, namespace, name string) (*appsv1.StatefulSet, error) {
	if r.canReadCache(ctx, namespace, CacheResourceStatefulSets) {
		if sts, err := r.cache.factory.Apps().V1().StatefulSets().Lister().StatefulSets(namespace).Get(name); err == nil {
			return sts, nil
		}
	}
	return r.client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r *topoReader) getDaemonSet(ctx context.Context, namespace, name string) (*appsv1.DaemonSet, error) {
	if r.canReadCache(ctx, namespace, CacheResourceDaemonSets) {
		if ds, err := r.cache.factory.Apps().V1().DaemonSets().Lister().DaemonSets(namespace).Get(name); err == nil {
			return ds, nil
		}
	}
	return r.client.AppsV1().DaemonSets(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r *topoReader) getJob(ctx context.Context, namespace, name string) (*batchv1.Job, error) {
	if r.canReadCache(ctx, namespace, CacheResourceJobs) {
		if job, err := r.cache.factory.Batch().V1().Jobs().Lister().Jobs(namespace).Get(name); err == nil {
			return job, nil
		}
	}
	return r.client.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r *topoReader) getCronJob(ctx context.Context, namespace, name string) (*batchv1.CronJob, error) {
	if r.canReadCache(ctx, namespace, CacheResourceCronJobs) {
		if cj, err := r.cache.factory.Batch().V1().CronJobs().Lister().CronJobs(namespace).Get(name); err == nil {
			return cj, nil
		}
	}
	return r.client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r *topoReader) getPod(ctx context.Context, namespace, name string) (*corev1.Pod, error) {
	if r.canReadCache(ctx, namespace, CacheResourcePods) {
		if pod, err := r.cache.factory.Core().V1().Pods().Lister().Pods(namespace).Get(name); err == nil {
			return pod, nil
		}
	}
	return r.client.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
}

func slicePointers[T any](items []T) []*T {
	out := make([]*T, 0, len(items))
	for i := range items {
		out = append(out, &items[i])
	}
	return out
}

func listPaginated[T any](
	ctx context.Context,
	clusterScoped bool,
	fetch func(ctx context.Context, opts metav1.ListOptions) ([]*T, string, error),
) ([]*T, error) {
	if !clusterScoped {
		items, _, err := fetch(ctx, metav1.ListOptions{ResourceVersion: "0"})
		return items, err
	}
	var all []*T
	continueToken := ""
	for len(all) < maxCRDTopoClusterScopedTotalItems {
		opts := metav1.ListOptions{
			Limit:    maxCRDTopoClusterScopedListLimit,
			Continue: continueToken,
		}
		if continueToken == "" {
			// Kubernetes APIServer 不允许同时传递 resourceVersion="0" 与 continue 令牌
			opts.ResourceVersion = "0"
		}
		page, next, err := fetch(ctx, opts)
		if err != nil {
			return all, err
		}
		all = append(all, page...)
		if next == "" || len(page) == 0 {
			break
		}
		continueToken = next
	}
	if len(all) > maxCRDTopoClusterScopedTotalItems {
		all = all[:maxCRDTopoClusterScopedTotalItems]
	}
	return all, nil
}

func listWithCacheOrAPIServer[T any](
	ctx context.Context,
	r *topoReader,
	res CacheResource,
	namespace string,
	clusterScoped bool,
	fromCache func() ([]*T, error),
	fromAPIServer func(ctx context.Context, opts metav1.ListOptions) ([]*T, string, error),
) ([]*T, error) {
	if r.canReadCache(ctx, namespace, res) {
		if items, err := fromCache(); err == nil {
			return items, nil
		}
	}
	return listPaginated(ctx, clusterScoped, fromAPIServer)
}

func (r *topoReader) listDeployments(ctx context.Context, namespace string, clusterScoped bool) ([]*appsv1.Deployment, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceDeployments, namespace, clusterScoped,
		func() ([]*appsv1.Deployment, error) {
			l := r.cache.factory.Apps().V1().Deployments().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.Deployments(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*appsv1.Deployment, string, error) {
			res, err := r.client.AppsV1().Deployments(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listStatefulSets(ctx context.Context, namespace string, clusterScoped bool) ([]*appsv1.StatefulSet, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceStatefulSets, namespace, clusterScoped,
		func() ([]*appsv1.StatefulSet, error) {
			l := r.cache.factory.Apps().V1().StatefulSets().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.StatefulSets(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*appsv1.StatefulSet, string, error) {
			res, err := r.client.AppsV1().StatefulSets(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listDaemonSets(ctx context.Context, namespace string, clusterScoped bool) ([]*appsv1.DaemonSet, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceDaemonSets, namespace, clusterScoped,
		func() ([]*appsv1.DaemonSet, error) {
			l := r.cache.factory.Apps().V1().DaemonSets().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.DaemonSets(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*appsv1.DaemonSet, string, error) {
			res, err := r.client.AppsV1().DaemonSets(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listCronJobs(ctx context.Context, namespace string, clusterScoped bool) ([]*batchv1.CronJob, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceCronJobs, namespace, clusterScoped,
		func() ([]*batchv1.CronJob, error) {
			l := r.cache.factory.Batch().V1().CronJobs().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.CronJobs(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*batchv1.CronJob, string, error) {
			res, err := r.client.BatchV1().CronJobs(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listReplicaSets(ctx context.Context, namespace string, clusterScoped bool) ([]*appsv1.ReplicaSet, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceReplicaSets, namespace, clusterScoped,
		func() ([]*appsv1.ReplicaSet, error) {
			l := r.cache.factory.Apps().V1().ReplicaSets().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.ReplicaSets(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*appsv1.ReplicaSet, string, error) {
			res, err := r.client.AppsV1().ReplicaSets(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listJobs(ctx context.Context, namespace string, clusterScoped bool) ([]*batchv1.Job, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceJobs, namespace, clusterScoped,
		func() ([]*batchv1.Job, error) {
			l := r.cache.factory.Batch().V1().Jobs().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.Jobs(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*batchv1.Job, string, error) {
			res, err := r.client.BatchV1().Jobs(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listPods(ctx context.Context, namespace string, clusterScoped bool) ([]*corev1.Pod, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourcePods, namespace, clusterScoped,
		func() ([]*corev1.Pod, error) {
			l := r.cache.factory.Core().V1().Pods().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.Pods(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*corev1.Pod, string, error) {
			res, err := r.client.CoreV1().Pods(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listServices(ctx context.Context, namespace string, clusterScoped bool) ([]*corev1.Service, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceServices, namespace, clusterScoped,
		func() ([]*corev1.Service, error) {
			l := r.cache.factory.Core().V1().Services().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.Services(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*corev1.Service, string, error) {
			res, err := r.client.CoreV1().Services(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listIngresses(ctx context.Context, namespace string, clusterScoped bool) ([]*networkingv1.Ingress, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceIngresses, namespace, clusterScoped,
		func() ([]*networkingv1.Ingress, error) {
			l := r.cache.factory.Networking().V1().Ingresses().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.Ingresses(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*networkingv1.Ingress, string, error) {
			res, err := r.client.NetworkingV1().Ingresses(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listConfigMaps(ctx context.Context, namespace string, clusterScoped bool) ([]*corev1.ConfigMap, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourceConfigMaps, namespace, clusterScoped,
		func() ([]*corev1.ConfigMap, error) {
			l := r.cache.factory.Core().V1().ConfigMaps().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.ConfigMaps(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*corev1.ConfigMap, string, error) {
			res, err := r.client.CoreV1().ConfigMaps(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listPVCs(ctx context.Context, namespace string, clusterScoped bool) ([]*corev1.PersistentVolumeClaim, error) {
	return listWithCacheOrAPIServer(
		ctx, r, CacheResourcePVCs, namespace, clusterScoped,
		func() ([]*corev1.PersistentVolumeClaim, error) {
			l := r.cache.factory.Core().V1().PersistentVolumeClaims().Lister()
			if namespace == metav1.NamespaceAll {
				return l.List(labels.Everything())
			}
			return l.PersistentVolumeClaims(namespace).List(labels.Everything())
		},
		func(ctx context.Context, opts metav1.ListOptions) ([]*corev1.PersistentVolumeClaim, string, error) {
			res, err := r.client.CoreV1().PersistentVolumeClaims(namespace).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return slicePointers(res.Items), res.Continue, nil
		},
	)
}

func (r *topoReader) listSecrets(ctx context.Context, namespace string, clusterScoped bool) ([]*corev1.Secret, error) {
	return listPaginated(ctx, clusterScoped, func(ctx context.Context, opts metav1.ListOptions) ([]*corev1.Secret, string, error) {
		res, err := r.client.CoreV1().Secrets(namespace).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return slicePointers(res.Items), res.Continue, nil
	})
}
