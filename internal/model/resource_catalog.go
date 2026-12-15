package model

import "time"

// 扩展资源配置目录枚举常量。
const (
	ExtResourceMatchExact  = "exact"
	ExtResourceMatchPrefix = "prefix"

	ExtResourceCategoryAccelerator = "accelerator"
	ExtResourceCategoryNetwork     = "network"
	ExtResourceCategoryMemory      = "memory"
	ExtResourceCategoryStorage     = "storage"
	ExtResourceCategoryOther       = "other"

	ExtResourceFormatCount     = "count"
	ExtResourceFormatBytes     = "bytes"
	ExtResourceFormatMiB       = "mib"
	ExtResourceFormatPercent   = "percent"
	ExtResourceFormatBandwidth = "bandwidth"
	ExtResourceFormatRaw       = "raw"

	ExtResourceDisplaySlot  = "slot"
	ExtResourceDisplayBar   = "bar"
	ExtResourceDisplayBadge = "badge"
)

// ExtendedResourceDefinition 描述一条持久化在数据库中的 Kubernetes 扩展资源语义与展示配置记录。
type ExtendedResourceDefinition struct {
	ID            string    `json:"id"`
	ResourceKey   string    `json:"resource_key"`
	MatchType     string    `json:"match_type"`
	DisplayName   string    `json:"display_name"`
	DisplayNameZh string    `json:"display_name_zh"`
	ShortName     string    `json:"short_name"`
	Category      string    `json:"category"`
	Vendor        string    `json:"vendor"`
	Unit          string    `json:"unit"`
	ValueFormat   string    `json:"value_format"`
	DisplayMode   string    `json:"display_mode"`
	ColorTone     string    `json:"color_tone"`
	QuotaKey      string    `json:"quota_key"`
	NodeLabelKeys []string  `json:"node_label_keys"`
	Description   string    `json:"description"`
	SortOrder     int       `json:"sort_order"`
	Builtin       bool      `json:"builtin"`
	Enabled       bool      `json:"enabled"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ExtendedResourceQuery 定义扩展资源配置列表筛选参数。
type ExtendedResourceQuery struct {
	Category string `form:"category"`
	Search   string `form:"search"`
	Enabled  *bool  `form:"enabled"`
}

// CreateExtendedResourceInput 定义新增扩展资源配置记录请求参数。
type CreateExtendedResourceInput struct {
	ResourceKey   string   `json:"resource_key" binding:"required,min=2,max=191"`
	MatchType     string   `json:"match_type"`
	DisplayName   string   `json:"display_name" binding:"required,min=1,max=128"`
	DisplayNameZh string   `json:"display_name_zh" binding:"max=128"`
	ShortName     string   `json:"short_name" binding:"max=32"`
	Category      string   `json:"category" binding:"required"`
	Vendor        string   `json:"vendor" binding:"max=64"`
	Unit          string   `json:"unit" binding:"max=32"`
	ValueFormat   string   `json:"value_format"`
	DisplayMode   string   `json:"display_mode"`
	ColorTone     string   `json:"color_tone"`
	QuotaKey      string   `json:"quota_key" binding:"max=191"`
	NodeLabelKeys []string `json:"node_label_keys"`
	Description   string   `json:"description" binding:"max=1000"`
	SortOrder     *int     `json:"sort_order"`
	Enabled       *bool    `json:"enabled"`
}

// UpdateExtendedResourceInput 定义更新扩展资源配置记录请求参数（携带乐观锁版本号）。
type UpdateExtendedResourceInput struct {
	ResourceKey   *string  `json:"resource_key"`
	MatchType     *string  `json:"match_type"`
	DisplayName   *string  `json:"display_name"`
	DisplayNameZh *string  `json:"display_name_zh"`
	ShortName     *string  `json:"short_name"`
	Category      *string  `json:"category"`
	Vendor        *string  `json:"vendor"`
	Unit          *string  `json:"unit"`
	ValueFormat   *string  `json:"value_format"`
	DisplayMode   *string  `json:"display_mode"`
	ColorTone     *string  `json:"color_tone"`
	QuotaKey      *string  `json:"quota_key"`
	NodeLabelKeys []string `json:"node_label_keys"`
	Description   *string  `json:"description"`
	SortOrder     *int     `json:"sort_order"`
	Enabled       *bool    `json:"enabled"`
	Version       int      `json:"version" binding:"required,min=1"`
}

// ExtendedResourceResetResult 描述恢复/补齐内置扩展资源定义的结果。
type ExtendedResourceResetResult struct {
	RestoredCount int                          `json:"restored_count"`
	Items         []ExtendedResourceDefinition `json:"items"`
}

// BuiltinExtendedResourceDefinitions 返回完整的内置扩展资源默认配置列表（与 000021 迁移保持一致，供恢复默认和单元测试使用）。
func BuiltinExtendedResourceDefinitions() []ExtendedResourceDefinition {
	def := func(
		id, key, matchType, name, nameZh, shortName, category, vendor, unit, valFmt, dispMode, tone, quotaKey string,
		labels []string, desc string, order int,
	) ExtendedResourceDefinition {
		if labels == nil {
			labels = []string{}
		}
		return ExtendedResourceDefinition{
			ID: id, ResourceKey: key, MatchType: matchType,
			DisplayName: name, DisplayNameZh: nameZh, ShortName: shortName,
			Category: category, Vendor: vendor, Unit: unit,
			ValueFormat: valFmt, DisplayMode: dispMode, ColorTone: tone,
			QuotaKey: quotaKey, NodeLabelKeys: labels, Description: desc,
			SortOrder: order, Builtin: true, Enabled: true, Version: 1,
		}
	}
	return []ExtendedResourceDefinition{
		// Accelerators
		def("builtin-nvidia-gpu", "nvidia.com/gpu", "exact", "NVIDIA GPU", "NVIDIA GPU 显卡", "NV-GPU", "accelerator", "nvidia", "Card", "count", "slot", "violet", "requests.nvidia.com/gpu", []string{"nvidia.com/gpu.product", "nvidia.com/gpu.memory", "nvidia.com/gpu.family", "accelerator"}, "NVIDIA CUDA GPU exposed by nvidia-device-plugin / GPU Operator", 10),
		def("builtin-nvidia-mig", "nvidia.com/mig-", "prefix", "NVIDIA MIG Slice", "NVIDIA MIG 切分实例", "NV-MIG", "accelerator", "nvidia", "Slice", "count", "slot", "violet", "", []string{"nvidia.com/gpu.product", "nvidia.com/mig.config"}, "NVIDIA Multi-Instance GPU (MIG) hardware-isolated slices (e.g. nvidia.com/mig-1g.10gb)", 12),
		def("builtin-nvidia-vgpu", "nvidia.com/vgpu", "exact", "NVIDIA vGPU (HAMi)", "NVIDIA vGPU 虚拟卡", "vGPU", "accelerator", "hami", "vGPU", "count", "slot", "violet", "requests.nvidia.com/vgpu", []string{"nvidia.com/gpu.product"}, "Virtualized GPU device exposed by HAMi / vGPU device plugin", 14),
		def("builtin-nvidia-gpumem", "nvidia.com/gpumem", "exact", "NVIDIA vGPU Memory", "NVIDIA vGPU 显存", "vGPU-Mem", "accelerator", "hami", "MiB", "mib", "bar", "violet", "requests.nvidia.com/gpumem", []string{"nvidia.com/gpu.product"}, "Fractional GPU memory allocation in MiB (HAMi / vGPU)", 15),
		def("builtin-nvidia-gpucores", "nvidia.com/gpucores", "exact", "NVIDIA vGPU Cores", "NVIDIA vGPU 算力占比", "vGPU-Core", "accelerator", "hami", "%", "percent", "bar", "violet", "requests.nvidia.com/gpucores", []string{"nvidia.com/gpu.product"}, "Fractional GPU compute core share in percentage (HAMi / vGPU)", 16),
		def("builtin-amd-gpu", "amd.com/gpu", "exact", "AMD GPU", "AMD GPU 显卡", "AMD-GPU", "accelerator", "amd", "Card", "count", "slot", "rose", "requests.amd.com/gpu", []string{"amd.com/gpu.product-name", "beta.amd.com/gpu.product-name", "accelerator"}, "AMD ROCm GPU exposed by amd-gpu-device-plugin", 20),
		def("builtin-intel-gpu", "intel.com/gpu", "exact", "Intel GPU", "Intel GPU 显卡", "Intel-GPU", "accelerator", "intel", "Card", "count", "slot", "sky", "requests.intel.com/gpu", []string{"intel.feature.node.kubernetes.io/gpu", "accelerator"}, "Intel GPU exposed by Intel GPU Device Plugin", 25),
		def("builtin-intel-i915", "gpu.intel.com/i915", "exact", "Intel i915 GPU", "Intel i915 核显/独显", "i915", "accelerator", "intel", "Card", "count", "slot", "sky", "requests.gpu.intel.com/i915", []string{"intel.feature.node.kubernetes.io/gpu"}, "Intel i915 GPU resource exposed by Intel Device Plugins Operator", 26),
		def("builtin-huawei-ascend", "huawei.com/Ascend", "prefix", "Huawei Ascend NPU", "华为昇腾 NPU", "Ascend", "accelerator", "huawei", "Card", "count", "slot", "rose", "", []string{"accelerator/huawei-npu", "huawei.com/npu.product", "host-arch"}, "Huawei Ascend AI NPU (e.g. huawei.com/Ascend910, huawei.com/Ascend310P)", 30),
		def("builtin-huawei-ascend-lower", "huawei.com/ascend", "prefix", "Huawei Ascend NPU", "华为昇腾 NPU", "Ascend", "accelerator", "huawei", "Card", "count", "slot", "rose", "", []string{"accelerator/huawei-npu", "huawei.com/npu.product"}, "Huawei Ascend AI NPU lowercase device plugin prefix", 31),
		def("builtin-cambricon-mlu", "cambricon.com/mlu", "prefix", "Cambricon MLU", "寒武纪 MLU 加速卡", "MLU", "accelerator", "cambricon", "Card", "count", "slot", "indigo", "", []string{"cambricon.com/mlu.product"}, "Cambricon MLU AI accelerator device plugin resource", 35),
		def("builtin-enflame-gcu", "enflame.com/gcu", "prefix", "Enflame GCU", "燧原 GCU 加速卡", "GCU", "accelerator", "enflame", "Card", "count", "slot", "indigo", "", []string{"enflame.com/gcu.product"}, "Enflame GCU AI accelerator device plugin resource", 36),
		def("builtin-iluvatar-gpu", "iluvatar.ai/gpu", "exact", "Iluvatar Corex GPU", "天数智芯 GPU", "Iluvatar", "accelerator", "iluvatar", "Card", "count", "slot", "indigo", "requests.iluvatar.ai/gpu", []string{"iluvatar.ai/gpu.product"}, "Iluvatar Corex GPGPU accelerator", 37),
		def("builtin-mthreads-vgpu", "mthreads.com/", "prefix", "Moore Threads GPU", "摩尔线程 GPU", "MThreads", "accelerator", "mthreads", "Card", "count", "slot", "indigo", "", []string{"mthreads.com/gpu.product"}, "Moore Threads GPU / vGPU accelerator resources", 38),
		def("builtin-hygon-dcu", "hygon.com/dcu", "prefix", "Hygon DCU", "海光 DCU 加速卡", "DCU", "accelerator", "hygon", "Card", "count", "slot", "indigo", "", []string{"hygon.com/dcu.product"}, "Hygon DCU accelerator resources", 39),
		def("builtin-metax-gpu", "metax-tech.com/", "prefix", "MetaX GPU", "沐曦 GPU", "MetaX", "accelerator", "metax", "Card", "count", "slot", "indigo", "", []string{"metax-tech.com/gpu.product"}, "MetaX GPU accelerator resources", 40),
		def("builtin-aliyun-gpu-mem", "aliyun.com/gpu-mem", "exact", "Aliyun Shared GPU Mem", "阿里云共享 GPU 显存", "ACK-VRAM", "accelerator", "aliyun", "GiB", "count", "bar", "amber", "requests.aliyun.com/gpu-mem", []string{"alibabacloud.com/gpu-card-model", "nvidia.com/gpu.product"}, "Aliyun ACK shared GPU memory allocation (GiB)", 45),
		def("builtin-aliyun-gpu-count", "aliyun.com/gpu-count", "exact", "Aliyun Shared GPU Count", "阿里云共享 GPU 卡数", "ACK-GPU", "accelerator", "aliyun", "Card", "count", "slot", "amber", "requests.aliyun.com/gpu-count", []string{"alibabacloud.com/gpu-card-model"}, "Aliyun ACK shared GPU device count", 46),
		def("builtin-aliyun-gpu-core", "aliyun.com/gpu-core.percentage", "exact", "Aliyun Shared GPU Core", "阿里云共享 GPU 算力", "ACK-Core", "accelerator", "aliyun", "%", "percent", "bar", "amber", "requests.aliyun.com/gpu-core.percentage", []string{"alibabacloud.com/gpu-card-model"}, "Aliyun ACK shared GPU compute core share (%)", 47),
		def("builtin-tencent-vcuda-core", "tencent.com/vcuda-core", "exact", "Tencent qGPU Core", "腾讯云 qGPU 算力", "qGPU-Core", "accelerator", "tencent", "%", "percent", "bar", "sky", "requests.tencent.com/vcuda-core", []string{"nvidia.com/gpu.product"}, "Tencent TKE qGPU / vCUDA compute core quota (100 = 1 full GPU)", 50),
		def("builtin-tencent-vcuda-memory", "tencent.com/vcuda-memory", "exact", "Tencent qGPU Memory", "腾讯云 qGPU 显存", "qGPU-Mem", "accelerator", "tencent", "256MiB", "count", "bar", "sky", "requests.tencent.com/vcuda-memory", []string{"nvidia.com/gpu.product"}, "Tencent TKE qGPU / vCUDA memory slices (unit: 256MiB)", 51),
		def("builtin-google-tpu", "google.com/tpu", "exact", "Google Cloud TPU", "Google Cloud TPU", "TPU", "accelerator", "google", "Chip", "count", "slot", "emerald", "requests.google.com/tpu", []string{"cloud.google.com/gke-tpu-accelerator", "cloud.google.com/gke-tpu-topology"}, "Google Cloud TPU accelerator chips", 55),
		def("builtin-aws-neuron", "aws.amazon.com/neuron", "prefix", "AWS Neuron Accelerator", "AWS Neuron 加速芯片", "Neuron", "accelerator", "aws", "Core", "count", "slot", "amber", "", []string{"node.kubernetes.io/instance-type"}, "AWS Inferentia / Trainium Neuron cores & devices", 56),
		def("builtin-habana-gaudi", "habana.ai/gaudi", "exact", "Intel Gaudi Accelerator", "Intel Gaudi 加速卡", "Gaudi", "accelerator", "intel", "Card", "count", "slot", "sky", "requests.habana.ai/gaudi", []string{"habana.ai/gaudi.product"}, "Intel Habana Gaudi AI accelerator", 57),
		def("builtin-xilinx-fpga", "xilinx.com/fpga", "prefix", "AMD/Xilinx FPGA", "Xilinx FPGA 加速卡", "FPGA", "accelerator", "amd", "Card", "count", "slot", "indigo", "", []string{"xilinx.com/fpga.product"}, "Xilinx FPGA device plugin extended resources", 58),

		// Network
		def("builtin-rdma-hca", "rdma/hca", "exact", "RDMA HCA", "RDMA 高速网卡 (HCA)", "RDMA", "network", "rdma", "Port", "count", "slot", "cyan", "requests.rdma/hca", []string{"feature.node.kubernetes.io/network-rdma.capable", "feature.node.kubernetes.io/network-rdma.available"}, "RDMA / InfiniBand Host Channel Adapter exposed by k8s-rdma-shared-dev-plugin", 110),
		def("builtin-rdma-shared", "rdma/rdma_shared_device", "prefix", "RDMA Shared Device", "RDMA 共享通道", "RDMA-Shr", "network", "rdma", "Chan", "count", "bar", "cyan", "", []string{"feature.node.kubernetes.io/network-rdma.capable"}, "Shared RDMA device channels for distributed AI training", 112),
		def("builtin-rdma-generic", "rdma/", "prefix", "RDMA Network Device", "RDMA 网络设备", "RDMA", "network", "rdma", "Dev", "count", "slot", "cyan", "", []string{"feature.node.kubernetes.io/network-rdma.capable"}, "Generic RDMA device plugin resource prefix", 119),
		def("builtin-mellanox-net", "mellanox.com/", "prefix", "NVIDIA Mellanox NIC", "Mellanox 高速网卡", "Mellanox", "network", "mellanox", "Port", "count", "slot", "cyan", "", []string{"feature.node.kubernetes.io/network-sriov.capable"}, "Mellanox InfiniBand / RoCE / SR-IOV NIC resources", 120),
		def("builtin-nvidia-roce", "nvidia.com/roce", "prefix", "NVIDIA RoCE NIC", "NVIDIA RoCE 网卡", "RoCE", "network", "nvidia", "Port", "count", "slot", "cyan", "", []string{"feature.node.kubernetes.io/network-rdma.capable"}, "NVIDIA RoCEv2 RDMA network interface resources", 122),
		def("builtin-intel-sriov", "intel.com/sriov", "prefix", "Intel SR-IOV VF", "Intel SR-IOV 虚拟网卡", "SR-IOV", "network", "intel", "VF", "count", "slot", "cyan", "", []string{"feature.node.kubernetes.io/network-sriov.capable"}, "Intel SR-IOV network Virtual Functions", 125),
		def("builtin-openshift-sriov", "openshift.io/sriov", "prefix", "SR-IOV Network VF", "SR-IOV 虚拟网卡", "SR-IOV", "network", "openshift", "VF", "count", "slot", "cyan", "", []string{"feature.node.kubernetes.io/network-sriov.capable"}, "SR-IOV Network Operator Virtual Functions", 126),
		def("builtin-aliyun-eni-ip", "aliyun/eni-ip", "exact", "Aliyun ENI IP", "阿里云 Terway ENI IP", "ENI-IP", "network", "aliyun", "IP", "count", "bar", "sky", "requests.aliyun/eni-ip", []string{"topology.kubernetes.io/zone"}, "Aliyun Terway shared ENI Pod IP pool capacity", 130),
		def("builtin-aliyun-erdma", "aliyun/erdma", "exact", "Aliyun eRDMA", "阿里云 eRDMA 网卡", "eRDMA", "network", "aliyun", "Dev", "count", "slot", "cyan", "requests.aliyun/erdma", []string{"alibabacloud.com/erdma"}, "Aliyun Elastic RDMA (eRDMA) device resource", 131),
		def("builtin-aws-pod-eni", "vpc.amazonaws.com/pod-eni", "exact", "AWS VPC Pod ENI", "AWS 弹性网卡 (Pod ENI)", "Pod-ENI", "network", "aws", "ENI", "count", "bar", "sky", "requests.vpc.amazonaws.com/pod-eni", []string{"vpc.amazonaws.com/has-trunk-attached"}, "AWS VPC CNI branch ENI for security-groups-for-pods", 135),
		def("builtin-aws-efa", "vpc.amazonaws.com/efa", "exact", "AWS EFA Adapter", "AWS EFA 高性能网卡", "EFA", "network", "aws", "Dev", "count", "slot", "cyan", "requests.vpc.amazonaws.com/efa", []string{"node.kubernetes.io/instance-type"}, "AWS Elastic Fabric Adapter for HPC / ML networking", 136),
		def("builtin-tencent-eni-ip", "tke.cloud.tencent.com/eni-ip", "exact", "Tencent TKE ENI IP", "腾讯云 TKE 弹性网卡 IP", "ENI-IP", "network", "tencent", "IP", "count", "bar", "sky", "requests.tke.cloud.tencent.com/eni-ip", []string{"topology.kubernetes.io/zone"}, "Tencent TKE VPC-CNI shared ENI IP allocation", 140),
		def("builtin-tencent-direct-eni", "tke.cloud.tencent.com/direct-eni", "exact", "Tencent Direct ENI", "腾讯云独占弹性网卡", "Direct-ENI", "network", "tencent", "ENI", "count", "slot", "sky", "requests.tke.cloud.tencent.com/direct-eni", []string{"topology.kubernetes.io/zone"}, "Tencent TKE dedicated ENI network interface", 141),
		def("builtin-multus-cni", "k8s.v1.cni.cncf.io/", "prefix", "Multus Network Device", "Multus 附加网卡设备", "Multus", "network", "kubernetes", "Dev", "count", "slot", "cyan", "", nil, "Multus CNI NetworkAttachmentDefinition associated device resources", 145),

		// Memory
		def("builtin-hugepages-2mi", "hugepages-2Mi", "exact", "Hugepages 2Mi", "大页内存 (2Mi)", "HP-2Mi", "memory", "kubernetes", "Bytes", "bytes", "bar", "emerald", "requests.hugepages-2Mi", nil, "Linux 2MiB transparent/explicit Hugepages memory pool", 210),
		def("builtin-hugepages-1gi", "hugepages-1Gi", "exact", "Hugepages 1Gi", "大页内存 (1Gi)", "HP-1Gi", "memory", "kubernetes", "Bytes", "bytes", "bar", "emerald", "requests.hugepages-1Gi", nil, "Linux 1GiB Hugepages memory pool for databases & DPDK", 211),
		def("builtin-hugepages-generic", "hugepages-", "prefix", "Hugepages", "大页内存", "Hugepages", "memory", "kubernetes", "Bytes", "bytes", "bar", "emerald", "", nil, "Generic Linux Hugepages memory pool", 219),

		// Storage
		def("builtin-ephemeral-storage", "ephemeral-storage", "exact", "Ephemeral Storage", "节点临时存储", "Eph-Disk", "storage", "kubernetes", "Bytes", "bytes", "bar", "amber", "requests.ephemeral-storage", nil, "Node local ephemeral storage for container writable layers, logs and emptyDir", 310),
		def("builtin-attachable-volumes", "attachable-volumes-", "prefix", "Attachable Volumes", "可挂载云盘槽位", "Attach-Vol", "storage", "kubernetes", "Vol", "count", "bar", "amber", "", nil, "Node CSI / cloud provider attachable block volume slot limit", 315),
		def("builtin-topolvm", "topolvm.io/", "prefix", "TopoLVM Local Storage", "TopoLVM 本地存储池", "TopoLVM", "storage", "topolvm", "Bytes", "bytes", "bar", "amber", "", nil, "TopoLVM capacity-aware local LVM storage", 320),
		def("builtin-openebs", "openebs.io/", "prefix", "OpenEBS Storage", "OpenEBS 本地存储", "OpenEBS", "storage", "openebs", "Bytes", "bytes", "bar", "amber", "", nil, "OpenEBS local storage extended resource", 321),

		// Other
		def("builtin-squat-device", "squat.ai/", "prefix", "Generic Host Device", "通用宿主机设备", "Device", "other", "kubernetes", "Dev", "count", "slot", "slate", "", nil, "Generic device plugin exposed host devices (e.g. /dev/fuse, /dev/tun)", 410),
		def("builtin-kubevirt-device", "devices.kubevirt.io/", "prefix", "KubeVirt Device", "KubeVirt 虚拟化设备", "KubeVirt", "other", "kubevirt", "Dev", "count", "slot", "slate", "", nil, "KubeVirt KVM / TUN / vhost-net / PCI passthrough devices", 415),
	}
}
