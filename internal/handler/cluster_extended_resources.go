package handler

import (
	"context"
	"net/http"
	"strings"

	"aero-kube/internal/model"

	"github.com/gin-gonic/gin"
)

// ExtendedResourcesHandlerService 定义 R3.6 与 R4.2–R4.7 扩展 Kubernetes 资源及 Helm Release 接口。
type ExtendedResourcesHandlerService interface {
	// R3.6 CRD / PVC / StorageClass / Reverse References
	GetCRD(ctx context.Context, clusterID, crdName string) (model.CRDDetail, error)
	DeleteCRD(ctx context.Context, clusterID, crdName string) error
	ResizePVC(ctx context.Context, clusterID, namespace, name string, input model.PVCResizeInput) (model.PVCDetail, error)
	SetDefaultStorageClass(ctx context.Context, clusterID, name string) (model.StorageClassDetail, error)
	GetConfigMapReferences(ctx context.Context, clusterID, namespace, name string) (model.ResourceReferencesResult, error)
	GetSecretReferences(ctx context.Context, clusterID, namespace, name string) (model.ResourceReferencesResult, error)

	// R4.2 Storage Extended
	ListPVs(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.PVItem], error)
	GetPV(ctx context.Context, clusterID, name string) (model.PVDetail, error)
	ApplyPVYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.PVDetail, error)
	DeletePV(ctx context.Context, clusterID, name string) error
	GetVolumeSnapshotStatus(ctx context.Context, clusterID string) (model.VolumeSnapshotStatus, error)
	ListVolumeSnapshots(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotItem], error)
	GetVolumeSnapshot(ctx context.Context, clusterID, namespace, name string) (model.VolumeSnapshotDetail, error)
	ApplyVolumeSnapshotYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.VolumeSnapshotDetail, error)
	DeleteVolumeSnapshot(ctx context.Context, clusterID, namespace, name string) error
	ListVolumeSnapshotClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.VolumeSnapshotClassItem], error)
	GetVolumeSnapshotClass(ctx context.Context, clusterID, name string) (model.VolumeSnapshotClassDetail, error)
	ApplyVolumeSnapshotClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.VolumeSnapshotClassDetail, error)
	DeleteVolumeSnapshotClass(ctx context.Context, clusterID, name string) error
	ListCSIDrivers(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.CSIDriverItem], error)
	GetCSIDriver(ctx context.Context, clusterID, name string) (model.CSIDriverDetail, error)
	ApplyCSIDriverYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.CSIDriverDetail, error)
	DeleteCSIDriver(ctx context.Context, clusterID, name string) error

	// R4.3 HPA & PDB
	ListHPAs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HPAItem], error)
	GetHPA(ctx context.Context, clusterID, namespace, name string) (model.HPADetail, error)
	ApplyHPAYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.HPADetail, error)
	DeleteHPA(ctx context.Context, clusterID, namespace, name string) error
	ListPDBs(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.PDBItem], error)
	GetPDB(ctx context.Context, clusterID, namespace, name string) (model.PDBDetail, error)
	ApplyPDBYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.PDBDetail, error)
	DeletePDB(ctx context.Context, clusterID, namespace, name string) error

	// R4.4 Network, IngressClass, EndpointSlice & Gateway API Extras
	ListNetworkPolicies(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.NetworkPolicyItem], error)
	GetNetworkPolicy(ctx context.Context, clusterID, namespace, name string) (model.NetworkPolicyDetail, error)
	ApplyNetworkPolicyYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.NetworkPolicyDetail, error)
	DeleteNetworkPolicy(ctx context.Context, clusterID, namespace, name string) error
	ListIngressClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.IngressClassItem], error)
	GetIngressClass(ctx context.Context, clusterID, name string) (model.IngressClassDetail, error)
	ApplyIngressClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.IngressClassDetail, error)
	DeleteIngressClass(ctx context.Context, clusterID, name string) error
	ListEndpointSlices(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.EndpointSliceItem], error)
	GetEndpointSlice(ctx context.Context, clusterID, namespace, name string) (model.EndpointSliceDetail, error)
	ListGRPCRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.GRPCRouteItem], error)
	GetGRPCRoute(ctx context.Context, clusterID, namespace, name string) (model.GRPCRouteDetail, error)
	ApplyGRPCRouteYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.GRPCRouteDetail, error)
	DeleteGRPCRoute(ctx context.Context, clusterID, namespace, name string) error
	ListTCPRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.TCPRouteItem], error)
	GetTCPRoute(ctx context.Context, clusterID, namespace, name string) (model.TCPRouteDetail, error)
	ApplyTCPRouteYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.TCPRouteDetail, error)
	DeleteTCPRoute(ctx context.Context, clusterID, namespace, name string) error
	ListTLSRoutes(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.TLSRouteItem], error)
	GetTLSRoute(ctx context.Context, clusterID, namespace, name string) (model.TLSRouteDetail, error)
	ApplyTLSRouteYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.TLSRouteDetail, error)
	DeleteTLSRoute(ctx context.Context, clusterID, namespace, name string) error
	ListReferenceGrants(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ReferenceGrantItem], error)
	GetReferenceGrant(ctx context.Context, clusterID, namespace, name string) (model.ReferenceGrantDetail, error)
	ApplyReferenceGrantYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ReferenceGrantDetail, error)
	DeleteReferenceGrant(ctx context.Context, clusterID, namespace, name string) error
	ListBackendTLSPolicies(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.BackendTLSPolicyItem], error)
	GetBackendTLSPolicy(ctx context.Context, clusterID, namespace, name string) (model.BackendTLSPolicyDetail, error)
	ApplyBackendTLSPolicyYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.BackendTLSPolicyDetail, error)
	DeleteBackendTLSPolicy(ctx context.Context, clusterID, namespace, name string) error

	// R4.5 K8s Native RBAC
	ListServiceAccounts(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ServiceAccountItem], error)
	GetServiceAccount(ctx context.Context, clusterID, namespace, name string) (model.ServiceAccountDetail, error)
	ApplyServiceAccountYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ServiceAccountDetail, error)
	DeleteServiceAccount(ctx context.Context, clusterID, namespace, name string) error
	ListK8sRoles(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error)
	GetK8sRole(ctx context.Context, clusterID, namespace, name string) (model.K8sRoleDetail, error)
	ApplyK8sRoleYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.K8sRoleDetail, error)
	DeleteK8sRole(ctx context.Context, clusterID, namespace, name string) error
	ListK8sClusterRoles(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleItem], error)
	GetK8sClusterRole(ctx context.Context, clusterID, name string) (model.K8sRoleDetail, error)
	ApplyK8sClusterRoleYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.K8sRoleDetail, error)
	DeleteK8sClusterRole(ctx context.Context, clusterID, name string) error
	ListK8sRoleBindings(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleBindingItem], error)
	GetK8sRoleBinding(ctx context.Context, clusterID, namespace, name string) (model.K8sRoleBindingDetail, error)
	ApplyK8sRoleBindingYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.K8sRoleBindingDetail, error)
	DeleteK8sRoleBinding(ctx context.Context, clusterID, namespace, name string) error
	ListK8sClusterRoleBindings(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.K8sRoleBindingItem], error)
	GetK8sClusterRoleBinding(ctx context.Context, clusterID, name string) (model.K8sRoleBindingDetail, error)
	ApplyK8sClusterRoleBindingYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.K8sRoleBindingDetail, error)
	DeleteK8sClusterRoleBinding(ctx context.Context, clusterID, name string) error

	// R4.6 Governance & Scheduling
	ListReplicaSets(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ReplicaSetItem], error)
	GetReplicaSet(ctx context.Context, clusterID, namespace, name string) (model.ReplicaSetDetail, error)
	ApplyReplicaSetYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ReplicaSetDetail, error)
	DeleteReplicaSet(ctx context.Context, clusterID, namespace, name string) error
	ListResourceQuotas(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.ResourceQuotaItem], error)
	GetResourceQuota(ctx context.Context, clusterID, namespace, name string) (model.ResourceQuotaDetail, error)
	ApplyResourceQuotaYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.ResourceQuotaDetail, error)
	DeleteResourceQuota(ctx context.Context, clusterID, namespace, name string) error
	ListLimitRanges(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.K8sLimitRangeItem], error)
	GetLimitRange(ctx context.Context, clusterID, namespace, name string) (model.K8sLimitRangeDetail, error)
	ApplyLimitRangeYAML(ctx context.Context, clusterID, namespace, name string, input model.ResourceYAMLInput) (model.K8sLimitRangeDetail, error)
	DeleteLimitRange(ctx context.Context, clusterID, namespace, name string) error
	ListPriorityClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.PriorityClassItem], error)
	GetPriorityClass(ctx context.Context, clusterID, name string) (model.PriorityClassDetail, error)
	ApplyPriorityClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.PriorityClassDetail, error)
	DeletePriorityClass(ctx context.Context, clusterID, name string) error
	ListRuntimeClasses(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.RuntimeClassItem], error)
	GetRuntimeClass(ctx context.Context, clusterID, name string) (model.RuntimeClassDetail, error)
	ApplyRuntimeClassYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.RuntimeClassDetail, error)
	DeleteRuntimeClass(ctx context.Context, clusterID, name string) error
	ListLeases(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.LeaseItem], error)
	GetLease(ctx context.Context, clusterID, namespace, name string) (model.LeaseDetail, error)
	DeleteLease(ctx context.Context, clusterID, namespace, name string) error
	ListMutatingWebhooks(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.WebhookConfigurationItem], error)
	GetMutatingWebhook(ctx context.Context, clusterID, name string) (model.WebhookConfigurationDetail, error)
	ApplyMutatingWebhookYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.WebhookConfigurationDetail, error)
	DeleteMutatingWebhook(ctx context.Context, clusterID, name string) error
	ListValidatingWebhooks(ctx context.Context, clusterID string, query model.ResourceListQuery) (model.RBACPage[model.WebhookConfigurationItem], error)
	GetValidatingWebhook(ctx context.Context, clusterID, name string) (model.WebhookConfigurationDetail, error)
	ApplyValidatingWebhookYAML(ctx context.Context, clusterID, name string, input model.ResourceYAMLInput) (model.WebhookConfigurationDetail, error)
	DeleteValidatingWebhook(ctx context.Context, clusterID, name string) error

	// R4.7 Helm Releases
	ListHelmReleases(ctx context.Context, clusterID, namespace string, query model.ResourceListQuery) (model.RBACPage[model.HelmReleaseItem], error)
	GetHelmRelease(ctx context.Context, clusterID, namespace, releaseName string) (model.HelmReleaseDetail, error)
	GetHelmReleaseHistory(ctx context.Context, clusterID, namespace, releaseName string) ([]model.HelmReleaseRevisionItem, error)
	RollbackHelmRelease(ctx context.Context, clusterID, namespace, releaseName string, input model.HelmReleaseRollbackInput) (model.HelmReleaseDetail, error)
	UninstallHelmRelease(ctx context.Context, clusterID, namespace, releaseName string) error
}

// RegisterExtendedResourceRoutes 在 /api/v1/clusters 下注册 R3.6 与 R4.2–R4.7 扩展资源及 Helm 路由。
func RegisterExtendedResourceRoutes(clusters *gin.RouterGroup, perm func(string) gin.HandlerFunc, svc ExtendedResourcesHandlerService) {
	if clusters == nil || svc == nil {
		return
	}

	// R3.6: CRD detail/delete, PVC resize, StorageClass set-default, ConfigMap/Secret reverse references
	clusters.GET("/:clusterId/crds/:crdName", perm("resources.read"), func(ctx *gin.Context) {
		if cid, crdName, ok := parseClusterAndParam(ctx, "crdName", 253, "CRD 名称不合法"); ok {
			res, err := svc.GetCRD(ctx.Request.Context(), cid, crdName)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.DELETE("/:clusterId/crds/:crdName", perm("clusters.write"), func(ctx *gin.Context) {
		if cid, crdName, ok := parseClusterAndParam(ctx, "crdName", 253, "CRD 名称不合法"); ok {
			writeDeleted(ctx, svc.DeleteCRD(ctx.Request.Context(), cid, crdName))
		}
	})
	clusters.POST("/:clusterId/namespaces/:name/pvcs/:resourceName/resize", perm("resources.write"), nsResourceJSONHandler("resourceName", 16<<10, svc.ResizePVC))
	clusters.POST("/:clusterId/storageclasses/:resourceName/set-default", perm("resources.write"), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "StorageClass 名称不合法"); ok {
			res, err := svc.SetDefaultStorageClass(ctx.Request.Context(), cid, name)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	clusters.GET("/:clusterId/namespaces/:name/configmaps/:resourceName/references", perm("resources.read"), nsResourceGetHandler("resourceName", svc.GetConfigMapReferences))
	clusters.GET("/:clusterId/namespaces/:name/secrets/:resourceName/references", perm("resources.read"), nsResourceGetHandler("resourceName", svc.GetSecretReferences))

	// R4.2: PV, VolumeSnapshot, VolumeSnapshotClass, CSIDriver
	regExtClusterCRUD(clusters, perm, "pvs", "clusters.read", "clusters.write", svc.ListPVs, svc.GetPV, svc.ApplyPVYAML, svc.DeletePV)
	clusters.GET("/:clusterId/volumesnapshot/status", perm("resources.read"), clusterGetHandler(svc.GetVolumeSnapshotStatus))
	regExtNSCRUD(clusters, perm, "volumesnapshots", "resources.read", "resources.write", svc.ListVolumeSnapshots, svc.GetVolumeSnapshot, svc.ApplyVolumeSnapshotYAML, svc.DeleteVolumeSnapshot)
	regExtClusterCRUD(clusters, perm, "volumesnapshotclasses", "resources.read", "resources.write", svc.ListVolumeSnapshotClasses, svc.GetVolumeSnapshotClass, svc.ApplyVolumeSnapshotClassYAML, svc.DeleteVolumeSnapshotClass)
	regExtClusterCRUD(clusters, perm, "csidrivers", "resources.read", "resources.write", svc.ListCSIDrivers, svc.GetCSIDriver, svc.ApplyCSIDriverYAML, svc.DeleteCSIDriver)

	// R4.3: HPA & PDB
	regExtNSCRUD(clusters, perm, "hpas", "workloads.read", "workloads.write", svc.ListHPAs, svc.GetHPA, svc.ApplyHPAYAML, svc.DeleteHPA)
	regExtNSCRUD(clusters, perm, "pdbs", "workloads.read", "workloads.write", svc.ListPDBs, svc.GetPDB, svc.ApplyPDBYAML, svc.DeletePDB)

	// R4.4: NetworkPolicy, IngressClass, EndpointSlice (read-only) & Gateway API Extras
	regExtNSCRUD(clusters, perm, "networkpolicies", "resources.read", "resources.write", svc.ListNetworkPolicies, svc.GetNetworkPolicy, svc.ApplyNetworkPolicyYAML, svc.DeleteNetworkPolicy)
	regExtClusterCRUD(clusters, perm, "ingressclasses", "resources.read", "resources.write", svc.ListIngressClasses, svc.GetIngressClass, svc.ApplyIngressClassYAML, svc.DeleteIngressClass)
	clusters.GET("/:clusterId/namespaces/:name/endpointslices", perm("resources.read"), nsQueryHandler("查询参数非法", svc.ListEndpointSlices))
	clusters.GET("/:clusterId/namespaces/:name/endpointslices/:resourceName", perm("resources.read"), nsResourceGetHandler("resourceName", svc.GetEndpointSlice))

	regExtNSCRUD(clusters, perm, "grpcroutes", "resources.read", "resources.write", svc.ListGRPCRoutes, svc.GetGRPCRoute, svc.ApplyGRPCRouteYAML, svc.DeleteGRPCRoute)
	regExtNSCRUD(clusters, perm, "tcproutes", "resources.read", "resources.write", svc.ListTCPRoutes, svc.GetTCPRoute, svc.ApplyTCPRouteYAML, svc.DeleteTCPRoute)
	regExtNSCRUD(clusters, perm, "tlsroutes", "resources.read", "resources.write", svc.ListTLSRoutes, svc.GetTLSRoute, svc.ApplyTLSRouteYAML, svc.DeleteTLSRoute)
	regExtNSCRUD(clusters, perm, "referencegrants", "resources.read", "resources.write", svc.ListReferenceGrants, svc.GetReferenceGrant, svc.ApplyReferenceGrantYAML, svc.DeleteReferenceGrant)
	regExtNSCRUD(clusters, perm, "backendtlspolicies", "resources.read", "resources.write", svc.ListBackendTLSPolicies, svc.GetBackendTLSPolicy, svc.ApplyBackendTLSPolicyYAML, svc.DeleteBackendTLSPolicy)

	// R4.5: K8s Native RBAC
	regExtNSCRUD(clusters, perm, "serviceaccounts", "clusters.read", "clusters.write", svc.ListServiceAccounts, svc.GetServiceAccount, svc.ApplyServiceAccountYAML, svc.DeleteServiceAccount)
	regExtNSCRUD(clusters, perm, "roles", "clusters.read", "clusters.write", svc.ListK8sRoles, svc.GetK8sRole, svc.ApplyK8sRoleYAML, svc.DeleteK8sRole)
	regExtClusterCRUD(clusters, perm, "clusterroles", "clusters.read", "clusters.write", svc.ListK8sClusterRoles, svc.GetK8sClusterRole, svc.ApplyK8sClusterRoleYAML, svc.DeleteK8sClusterRole)
	regExtNSCRUD(clusters, perm, "rolebindings", "clusters.read", "clusters.write", svc.ListK8sRoleBindings, svc.GetK8sRoleBinding, svc.ApplyK8sRoleBindingYAML, svc.DeleteK8sRoleBinding)
	regExtClusterCRUD(clusters, perm, "clusterrolebindings", "clusters.read", "clusters.write", svc.ListK8sClusterRoleBindings, svc.GetK8sClusterRoleBinding, svc.ApplyK8sClusterRoleBindingYAML, svc.DeleteK8sClusterRoleBinding)

	// R4.6: Governance & Scheduling
	regExtNSCRUD(clusters, perm, "replicasets", "workloads.read", "workloads.write", svc.ListReplicaSets, svc.GetReplicaSet, svc.ApplyReplicaSetYAML, svc.DeleteReplicaSet)
	regExtNSCRUD(clusters, perm, "resourcequotas", "resources.read", "resources.write", svc.ListResourceQuotas, svc.GetResourceQuota, svc.ApplyResourceQuotaYAML, svc.DeleteResourceQuota)
	regExtNSCRUD(clusters, perm, "limitranges", "resources.read", "resources.write", svc.ListLimitRanges, svc.GetLimitRange, svc.ApplyLimitRangeYAML, svc.DeleteLimitRange)
	regExtClusterCRUD(clusters, perm, "priorityclasses", "clusters.read", "clusters.write", svc.ListPriorityClasses, svc.GetPriorityClass, svc.ApplyPriorityClassYAML, svc.DeletePriorityClass)
	regExtClusterCRUD(clusters, perm, "runtimeclasses", "clusters.read", "clusters.write", svc.ListRuntimeClasses, svc.GetRuntimeClass, svc.ApplyRuntimeClassYAML, svc.DeleteRuntimeClass)

	clusters.GET("/:clusterId/namespaces/:name/leases", perm("clusters.read"), nsQueryHandler("查询参数非法", svc.ListLeases))
	clusters.GET("/:clusterId/namespaces/:name/leases/:resourceName", perm("clusters.read"), nsResourceGetHandler("resourceName", svc.GetLease))
	clusters.DELETE("/:clusterId/namespaces/:name/leases/:resourceName", perm("clusters.write"), nsResourceDeleteHandler("resourceName", svc.DeleteLease))

	regExtClusterCRUD(clusters, perm, "mutatingwebhookconfigurations", "clusters.read", "clusters.write", svc.ListMutatingWebhooks, svc.GetMutatingWebhook, svc.ApplyMutatingWebhookYAML, svc.DeleteMutatingWebhook)
	regExtClusterCRUD(clusters, perm, "validatingwebhookconfigurations", "clusters.read", "clusters.write", svc.ListValidatingWebhooks, svc.GetValidatingWebhook, svc.ApplyValidatingWebhookYAML, svc.DeleteValidatingWebhook)

	// R4.7: Helm Releases
	helmBase := "/:clusterId/namespaces/:name/helm-releases"
	helmItem := helmBase + "/:releaseName"
	clusters.GET(helmBase, perm("resources.read"), nsQueryHandler("查询参数非法", svc.ListHelmReleases))
	clusters.GET(helmItem, perm("resources.read"), nsResourceGetHandler("releaseName", svc.GetHelmRelease))
	clusters.GET(helmItem+"/history", perm("resources.read"), func(ctx *gin.Context) {
		if cid, ns, rel, ok := parseClusterNsResource(ctx, "releaseName"); ok {
			items, err := svc.GetHelmReleaseHistory(ctx.Request.Context(), cid, ns, rel)
			writeResult(ctx, http.StatusOK, gin.H{"items": items}, err)
		}
	})
	clusters.POST(helmItem+"/rollback", perm("resources.write"), nsResourceJSONHandler("releaseName", 16<<10, svc.RollbackHelmRelease))
	clusters.DELETE(helmItem, perm("resources.write"), nsResourceDeleteHandler("releaseName", svc.UninstallHelmRelease))
}

func applyDryRunQueryFlag(ctx *gin.Context, in *model.ResourceYAMLInput) {
	if q := strings.TrimSpace(ctx.Query("dry_run")); strings.EqualFold(q, "true") || q == "1" {
		in.DryRun = true
	}
}

func regExtNSCRUD[L, D any](
	g *gin.RouterGroup, perm func(string) gin.HandlerFunc, plural, readPerm, writePerm string,
	listFn func(context.Context, string, string, model.ResourceListQuery) (L, error),
	getFn func(context.Context, string, string, string) (D, error),
	applyFn func(context.Context, string, string, string, model.ResourceYAMLInput) (D, error),
	delFn func(context.Context, string, string, string) error,
) {
	base := "/:clusterId/namespaces/:name/" + plural
	item := base + "/:resourceName"
	g.GET(base, perm(readPerm), nsQueryHandler("查询参数非法", listFn))
	g.GET(item, perm(readPerm), nsResourceGetHandler("resourceName", getFn))
	g.PUT(item+"/yaml", perm(writePerm), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, ns, name, ok := parseClusterNsResource(ctx, "resourceName"); ok && bindClusterJSON(ctx, &in, 512<<10) {
			applyDryRunQueryFlag(ctx, &in)
			res, err := applyFn(ctx.Request.Context(), cid, ns, name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	g.DELETE(item, perm(writePerm), nsResourceDeleteHandler("resourceName", delFn))
}

func regExtClusterCRUD[L, D any](
	g *gin.RouterGroup, perm func(string) gin.HandlerFunc, plural, readPerm, writePerm string,
	listFn func(context.Context, string, model.ResourceListQuery) (L, error),
	getFn func(context.Context, string, string) (D, error),
	applyFn func(context.Context, string, string, model.ResourceYAMLInput) (D, error),
	delFn func(context.Context, string, string) error,
) {
	base := "/:clusterId/" + plural
	item := base + "/:resourceName"
	g.GET(base, perm(readPerm), clusterQueryHandler("查询参数非法", listFn))
	g.GET(item, perm(readPerm), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "资源名称不合法"); ok {
			res, err := getFn(ctx.Request.Context(), cid, name)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	g.PUT(item+"/yaml", perm(writePerm), func(ctx *gin.Context) {
		var in model.ResourceYAMLInput
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "资源名称不合法"); ok && bindClusterJSON(ctx, &in, 512<<10) {
			applyDryRunQueryFlag(ctx, &in)
			res, err := applyFn(ctx.Request.Context(), cid, name, in)
			writeResult(ctx, http.StatusOK, res, err)
		}
	})
	g.DELETE(item, perm(writePerm), func(ctx *gin.Context) {
		if cid, name, ok := parseClusterAndParam(ctx, "resourceName", 253, "资源名称不合法"); ok {
			writeDeleted(ctx, delFn(ctx.Request.Context(), cid, name))
		}
	})
}
