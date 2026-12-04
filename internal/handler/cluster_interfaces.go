package handler

import (
	"context"
	"io"

	"aero-kube/internal/model"
)

// ClusterCoreService 定义集群生命周期、节点运维、实时指标与数据范围权限接口。
type ClusterCoreService interface {
	TestConnection(ctx context.Context, input model.ClusterTestConnectionInput) (model.ClusterTestConnectionResult, error)
	List(ctx context.Context, query model.ClusterQuery) (model.ClusterListResult, error)
	Get(ctx context.Context, id string) (model.Cluster, error)
	Create(ctx context.Context, input model.ClusterCreateInput) (model.Cluster, error)
	Patch(ctx context.Context, id string, input model.ClusterPatchInput) (model.Cluster, error)
	UpdateCredential(ctx context.Context, id string, input model.ClusterCredentialInput) (model.Cluster, error)
	Sync(ctx context.Context, id string) (model.Cluster, error)
	Delete(ctx context.Context, id string, version int64) error

	ListNodes(ctx context.Context, clusterID string) ([]model.ClusterNode, error)
	SetNodeUnschedulable(ctx context.Context, clusterID, nodeName string, input model.NodeCordonInput) (model.ClusterNode, error)
	DrainNode(ctx context.Context, clusterID, nodeName string, input model.NodeDrainInput) (model.NodeDrainResult, error)
	UpdateNodeMetadata(ctx context.Context, clusterID, nodeName string, input model.NodeMetadataInput) (model.ClusterNode, error)

	GetNodeMetrics(ctx context.Context, clusterID string) (model.NodeMetricsSnapshot, error)
	GetPodMetrics(ctx context.Context, clusterID, namespace string) (model.PodMetricsSnapshot, error)

	ListRoleClusterScopes(ctx context.Context, roleID string) ([]model.RoleClusterScope, error)
	ReplaceRoleClusterScopes(ctx context.Context, roleID string, input model.RoleClusterScopesUpdateInput) ([]model.RoleClusterScope, error)
}

// NamespaceService 定义集群原生命名空间与配额管理接口。
type NamespaceService interface {
	ListNamespaces(ctx context.Context, clusterID string, query model.NamespaceQuery) (model.RBACPage[model.ClusterNamespace], error)
	GetNamespace(ctx context.Context, clusterID string, name string) (model.ClusterNamespaceDetail, error)
	CreateNamespace(ctx context.Context, clusterID string, input model.NamespaceCreateInput) (model.ClusterNamespaceDetail, error)
	PatchNamespace(ctx context.Context, clusterID string, name string, input model.NamespacePatchInput) (model.ClusterNamespaceDetail, error)
	UpdateNamespaceQuota(ctx context.Context, clusterID string, name string, input model.NamespaceQuotaConfig) (model.ClusterNamespaceDetail, error)
	DeleteNamespace(ctx context.Context, clusterID string, name string) error
}

// WorkloadService 定义工作负载、Pod 诊断、事件查询与 Apply YAML 接口。
type WorkloadService interface {
	ApplyClusterYAML(ctx context.Context, clusterID string, input model.ApplyYAMLInput) (model.ApplyYAMLResult, error)

	ListWorkloads(ctx context.Context, clusterID, namespace, kind string, query model.ResourceListQuery) (model.RBACPage[model.WorkloadItem], error)
	GetWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadDetail, error)
	GetWorkloadTopology(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadTopology, error)
	ScaleWorkload(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadScaleInput) (model.WorkloadItem, error)
	RestartWorkload(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	TriggerCronJob(ctx context.Context, clusterID, namespace, kind, name string) (model.WorkloadItem, error)
	SetWorkloadSuspended(ctx context.Context, clusterID, namespace, kind, name string, input model.WorkloadSuspendInput) (model.WorkloadItem, error)
	ListDeploymentRevisions(ctx context.Context, clusterID, namespace, name string) ([]model.DeploymentRevisionItem, error)
	RollbackDeployment(ctx context.Context, clusterID, namespace, name string, input model.WorkloadRollbackInput) (model.WorkloadItem, error)
	ApplyWorkloadYAML(ctx context.Context, clusterID, namespace, kind, name string, input model.ResourceYAMLInput) (model.WorkloadDetail, error)
	DeleteWorkload(ctx context.Context, clusterID, namespace, kind, name string) error

	ListPods(ctx context.Context, clusterID, namespace string, query model.PodQuery) (model.RBACPage[model.PodItem], error)
	GetPod(ctx context.Context, clusterID, namespace, podName string) (model.PodDetail, error)
	GetPodTopology(ctx context.Context, clusterID, namespace, podName string) (model.WorkloadTopology, error)
	DeletePod(ctx context.Context, clusterID, namespace, podName string) error
	GetPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery) (model.PodLogsResult, error)
	ListEvents(ctx context.Context, clusterID, namespace string, query model.EventQuery) (model.RBACPage[model.K8sEventItem], error)
}

// K8sResourceService 定义网络、配置、存储与 CRD/CR 扩展资源接口。
type K8sResourceService interface {
	ListServices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceItem], error)
	GetService(ctx context.Context, clusterID, namespace, name string) (model.ServiceDetail, error)
	ApplyServiceYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ServiceDetail, error)
	DeleteService(ctx context.Context, clusterID, namespace, name string) error

	ListConfigMaps(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ConfigMapItem], error)
	GetConfigMap(ctx context.Context, clusterID, namespace, name string) (model.ConfigMapDetail, error)
	ApplyConfigMapYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ConfigMapDetail, error)
	UpdateConfigMapData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.ConfigMapDetail, error)
	DeleteConfigMap(ctx context.Context, clusterID, namespace, name string) error

	ListSecrets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.SecretItem], error)
	GetSecretMasked(ctx context.Context, clusterID, namespace, name string) (model.SecretDetail, error)
	RevealSecretValues(ctx context.Context, clusterID, namespace, name string) (model.SecretRevealResult, error)
	ApplySecretYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.SecretDetail, error)
	UpdateSecretData(ctx context.Context, clusterID, namespace, name string, input model.ResourceDataInput) (model.SecretDetail, error)
	DeleteSecret(ctx context.Context, clusterID, namespace, name string) error

	ListIngresses(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.IngressItem], error)
	GetIngress(ctx context.Context, clusterID, namespace, name string) (model.IngressDetail, error)
	ApplyIngressYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.IngressDetail, error)
	DeleteIngress(ctx context.Context, clusterID, namespace, name string) error

	ListPVCs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PVCItem], error)
	GetPVC(ctx context.Context, clusterID, namespace, name string) (model.PVCDetail, error)
	ApplyPVCYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.PVCDetail, error)
	DeletePVC(ctx context.Context, clusterID, namespace, name string) error

	ListStorageClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.StorageClassItem], error)
	GetStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error)
	ApplyStorageClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.StorageClassDetail, error)
	DeleteStorageClass(ctx context.Context, clusterID, name string) error

	ListCRDs(ctx context.Context, clusterID string, query model.CRDQuery) (model.RBACPage[model.CRDItem], error)
	ListCustomObjects(ctx context.Context, clusterID, crdName string, query model.CustomObjectQuery) (model.RBACPage[model.CustomObjectItem], error)
	GetCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.CustomObjectDetail, error)
	GetCustomObjectTopology(ctx context.Context, clusterID, crdName, version, namespace, objectName string) (model.WorkloadTopology, error)
	ApplyCustomObjectYAML(ctx context.Context, clusterID, crdName, version, namespace, objectName string, input model.ResourceYAMLInput) (model.CustomObjectDetail, error)
	DeleteCustomObject(ctx context.Context, clusterID, crdName, version, namespace, objectName string) error

	GetGatewayAPIStatus(ctx context.Context, clusterID string) (model.GatewayAPICapabilities, error)
	ListGatewayClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.GatewayClassItem], error)
	GetGatewayClass(ctx context.Context, clusterID, name string) (model.GatewayClassDetail, error)
	ApplyGatewayClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.GatewayClassDetail, error)
	DeleteGatewayClass(ctx context.Context, clusterID, name string) error

	ListGateways(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GatewayItem], error)
	GetGateway(ctx context.Context, clusterID, namespace, name string) (model.GatewayDetail, error)
	ApplyGatewayYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.GatewayDetail, error)
	DeleteGateway(ctx context.Context, clusterID, namespace, name string) error

	ListHTTPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HTTPRouteItem], error)
	GetHTTPRoute(ctx context.Context, clusterID, namespace, name string) (model.HTTPRouteDetail, error)
	ApplyHTTPRouteYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.HTTPRouteDetail, error)
	DeleteHTTPRoute(ctx context.Context, clusterID, namespace, name string) error
}

// RemoteTerminalFileService 定义 WebSSH、Pod Exec/流式日志及宿主机/容器文件传输接口。
type RemoteTerminalFileService interface {
	GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfile, error)
	DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error
	SSHNode(ctx context.Context, clusterID, nodeName string, input model.NodeSSHInput, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error
	StreamPodLogs(ctx context.Context, clusterID, namespace, podName string, query model.PodLogsQuery, onLine func(line string) error) error
	ExecPod(ctx context.Context, clusterID, namespace, podName, container, shell string, stdin io.Reader, stdout, stderr io.Writer, resizeCh <-chan model.TerminalSize) error

	ListNodeSSHFiles(ctx context.Context, clusterID, nodeName, dirPath string) (model.RemoteFileListResult, error)
	UploadNodeSSHFile(ctx context.Context, clusterID, nodeName, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error)
	DownloadNodeSSHFile(ctx context.Context, clusterID, nodeName, filePath string, writer io.Writer) (string, error)
	ListPodFiles(ctx context.Context, clusterID, namespace, podName, container, dirPath string) (model.RemoteFileListResult, error)
	UploadPodFile(ctx context.Context, clusterID, namespace, podName, container, destDir, fileName string, reader io.Reader, size int64) (model.RemoteFileUploadResult, error)
	DownloadPodFile(ctx context.Context, clusterID, namespace, podName, container, filePath string, writer io.Writer) (string, error)
}

// ClusterPlatformService 组合上述五个领域子接口，用于向 ClusterHandler 注入完整集群平台能力。
type ClusterPlatformService interface {
	ClusterCoreService
	NamespaceService
	WorkloadService
	K8sResourceService
	RemoteTerminalFileService
}
