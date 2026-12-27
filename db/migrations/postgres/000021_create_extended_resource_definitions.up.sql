-- 扩展资源配置目录：集中定义 Kubernetes 异构算力、网络设备、大页内存、本地存储及自定义设备插件资源的语义与展示规则。
CREATE TABLE IF NOT EXISTS extended_resource_definitions (
  id              varchar(64)  PRIMARY KEY,
  resource_key    varchar(191) NOT NULL UNIQUE,
  match_type      varchar(16)  NOT NULL DEFAULT 'exact'
    CHECK (match_type IN ('exact', 'prefix')),
  display_name    varchar(128) NOT NULL,
  display_name_zh varchar(128) NOT NULL DEFAULT '',
  short_name      varchar(32)  NOT NULL DEFAULT '',
  category        varchar(32)  NOT NULL DEFAULT 'other'
    CHECK (category IN ('accelerator', 'network', 'memory', 'storage', 'other')),
  vendor          varchar(64)  NOT NULL DEFAULT '',
  unit            varchar(32)  NOT NULL DEFAULT '',
  value_format    varchar(24)  NOT NULL DEFAULT 'count'
    CHECK (value_format IN ('count', 'bytes', 'mib', 'percent', 'bandwidth', 'raw')),
  display_mode    varchar(24)  NOT NULL DEFAULT 'slot'
    CHECK (display_mode IN ('slot', 'bar', 'badge')),
  color_tone      varchar(24)  NOT NULL DEFAULT 'violet'
    CHECK (color_tone IN ('violet', 'emerald', 'sky', 'amber', 'rose', 'indigo', 'cyan', 'slate')),
  quota_key       varchar(191) NOT NULL DEFAULT '',
  node_label_keys text[]       NOT NULL DEFAULT '{}',
  description     text         NOT NULL DEFAULT '',
  sort_order      integer      NOT NULL DEFAULT 100,
  builtin         boolean      NOT NULL DEFAULT false,
  enabled         boolean      NOT NULL DEFAULT true,
  version         integer      NOT NULL DEFAULT 1,
  created_at      timestamptz  NOT NULL DEFAULT now(),
  updated_at      timestamptz  NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ext_res_defs_category_sort
  ON extended_resource_definitions (category, sort_order ASC, resource_key ASC);

CREATE INDEX IF NOT EXISTS idx_ext_res_defs_enabled
  ON extended_resource_definitions (enabled, sort_order ASC);

-- 新增扩展资源目录管理权限，并默认授予 superadmin 角色
INSERT INTO rbac_permissions (code, name, description, builtin) VALUES
  ('settings.resources.write', '管理扩展资源配置目录', '允许在系统配置中新增、编辑、启停及重置 Kubernetes 扩展资源（GPU/NPU/RDMA/网络/大页/存储等）展示与配额定义', true)
ON CONFLICT (code) DO NOTHING;

INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM rbac_roles r
CROSS JOIN rbac_permissions p
WHERE r.code = 'superadmin'
  AND p.code = 'settings.resources.write'
ON CONFLICT DO NOTHING;

-- 预置国内外主流 GPU / NPU / vGPU / RDMA / SR-IOV / ENI / Hugepages / 本地存储等内置扩展资源定义
INSERT INTO extended_resource_definitions (
  id, resource_key, match_type, display_name, display_name_zh, short_name,
  category, vendor, unit, value_format, display_mode, color_tone,
  quota_key, node_label_keys, description, sort_order, builtin, enabled
) VALUES
  -- ==================== Accelerators (GPU / NPU / vGPU / AI / FPGA) ====================
  ('builtin-nvidia-gpu', 'nvidia.com/gpu', 'exact', 'NVIDIA GPU', 'NVIDIA GPU 显卡', 'NV-GPU',
   'accelerator', 'nvidia', 'Card', 'count', 'slot', 'violet',
   'requests.nvidia.com/gpu', ARRAY['nvidia.com/gpu.product', 'nvidia.com/gpu.memory', 'nvidia.com/gpu.family', 'accelerator'],
   'NVIDIA CUDA GPU exposed by nvidia-device-plugin / GPU Operator', 10, true, true),

  ('builtin-nvidia-mig', 'nvidia.com/mig-', 'prefix', 'NVIDIA MIG Slice', 'NVIDIA MIG 切分实例', 'NV-MIG',
   'accelerator', 'nvidia', 'Slice', 'count', 'slot', 'violet',
   '', ARRAY['nvidia.com/gpu.product', 'nvidia.com/mig.config'],
   'NVIDIA Multi-Instance GPU (MIG) hardware-isolated slices (e.g. nvidia.com/mig-1g.10gb)', 12, true, true),

  ('builtin-nvidia-vgpu', 'nvidia.com/vgpu', 'exact', 'NVIDIA vGPU (HAMi)', 'NVIDIA vGPU 虚拟卡', 'vGPU',
   'accelerator', 'hami', 'vGPU', 'count', 'slot', 'violet',
   'requests.nvidia.com/vgpu', ARRAY['nvidia.com/gpu.product'],
   'Virtualized GPU device exposed by HAMi / vGPU device plugin', 14, true, true),

  ('builtin-nvidia-gpumem', 'nvidia.com/gpumem', 'exact', 'NVIDIA vGPU Memory', 'NVIDIA vGPU 显存', 'vGPU-Mem',
   'accelerator', 'hami', 'MiB', 'mib', 'bar', 'violet',
   'requests.nvidia.com/gpumem', ARRAY['nvidia.com/gpu.product'],
   'Fractional GPU memory allocation in MiB (HAMi / vGPU)', 15, true, true),

  ('builtin-nvidia-gpucores', 'nvidia.com/gpucores', 'exact', 'NVIDIA vGPU Cores', 'NVIDIA vGPU 算力占比', 'vGPU-Core',
   'accelerator', 'hami', '%', 'percent', 'bar', 'violet',
   'requests.nvidia.com/gpucores', ARRAY['nvidia.com/gpu.product'],
   'Fractional GPU compute core share in percentage (HAMi / vGPU)', 16, true, true),

  ('builtin-amd-gpu', 'amd.com/gpu', 'exact', 'AMD GPU', 'AMD GPU 显卡', 'AMD-GPU',
   'accelerator', 'amd', 'Card', 'count', 'slot', 'rose',
   'requests.amd.com/gpu', ARRAY['amd.com/gpu.product-name', 'beta.amd.com/gpu.product-name', 'accelerator'],
   'AMD ROCm GPU exposed by amd-gpu-device-plugin', 20, true, true),

  ('builtin-intel-gpu', 'intel.com/gpu', 'exact', 'Intel GPU', 'Intel GPU 显卡', 'Intel-GPU',
   'accelerator', 'intel', 'Card', 'count', 'slot', 'sky',
   'requests.intel.com/gpu', ARRAY['intel.feature.node.kubernetes.io/gpu', 'accelerator'],
   'Intel GPU exposed by Intel GPU Device Plugin', 25, true, true),

  ('builtin-intel-i915', 'gpu.intel.com/i915', 'exact', 'Intel i915 GPU', 'Intel i915 核显/独显', 'i915',
   'accelerator', 'intel', 'Card', 'count', 'slot', 'sky',
   'requests.gpu.intel.com/i915', ARRAY['intel.feature.node.kubernetes.io/gpu'],
   'Intel i915 GPU resource exposed by Intel Device Plugins Operator', 26, true, true),

  ('builtin-huawei-ascend', 'huawei.com/Ascend', 'prefix', 'Huawei Ascend NPU', '华为昇腾 NPU', 'Ascend',
   'accelerator', 'huawei', 'Card', 'count', 'slot', 'rose',
   '', ARRAY['accelerator/huawei-npu', 'huawei.com/npu.product', 'host-arch'],
   'Huawei Ascend AI NPU (e.g. huawei.com/Ascend910, huawei.com/Ascend310P)', 30, true, true),

  ('builtin-huawei-ascend-lower', 'huawei.com/ascend', 'prefix', 'Huawei Ascend NPU', '华为昇腾 NPU', 'Ascend',
   'accelerator', 'huawei', 'Card', 'count', 'slot', 'rose',
   '', ARRAY['accelerator/huawei-npu', 'huawei.com/npu.product'],
   'Huawei Ascend AI NPU lowercase device plugin prefix', 31, true, true),

  ('builtin-cambricon-mlu', 'cambricon.com/mlu', 'prefix', 'Cambricon MLU', '寒武纪 MLU 加速卡', 'MLU',
   'accelerator', 'cambricon', 'Card', 'count', 'slot', 'indigo',
   '', ARRAY['cambricon.com/mlu.product'],
   'Cambricon MLU AI accelerator device plugin resource', 35, true, true),

  ('builtin-enflame-gcu', 'enflame.com/gcu', 'prefix', 'Enflame GCU', '燧原 GCU 加速卡', 'GCU',
   'accelerator', 'enflame', 'Card', 'count', 'slot', 'indigo',
   '', ARRAY['enflame.com/gcu.product'],
   'Enflame GCU AI accelerator device plugin resource', 36, true, true),

  ('builtin-iluvatar-gpu', 'iluvatar.ai/gpu', 'exact', 'Iluvatar Corex GPU', '天数智芯 GPU', 'Iluvatar',
   'accelerator', 'iluvatar', 'Card', 'count', 'slot', 'indigo',
   'requests.iluvatar.ai/gpu', ARRAY['iluvatar.ai/gpu.product'],
   'Iluvatar Corex GPGPU accelerator', 37, true, true),

  ('builtin-mthreads-vgpu', 'mthreads.com/', 'prefix', 'Moore Threads GPU', '摩尔线程 GPU', 'MThreads',
   'accelerator', 'mthreads', 'Card', 'count', 'slot', 'indigo',
   '', ARRAY['mthreads.com/gpu.product'],
   'Moore Threads GPU / vGPU accelerator resources', 38, true, true),

  ('builtin-hygon-dcu', 'hygon.com/dcu', 'prefix', 'Hygon DCU', '海光 DCU 加速卡', 'DCU',
   'accelerator', 'hygon', 'Card', 'count', 'slot', 'indigo',
   '', ARRAY['hygon.com/dcu.product'],
   'Hygon DCU accelerator resources', 39, true, true),

  ('builtin-metax-gpu', 'metax-tech.com/', 'prefix', 'MetaX GPU', '沐曦 GPU', 'MetaX',
   'accelerator', 'metax', 'Card', 'count', 'slot', 'indigo',
   '', ARRAY['metax-tech.com/gpu.product'],
   'MetaX GPU accelerator resources', 40, true, true),

  ('builtin-aliyun-gpu-mem', 'aliyun.com/gpu-mem', 'exact', 'Aliyun Shared GPU Mem', '阿里云共享 GPU 显存', 'ACK-VRAM',
   'accelerator', 'aliyun', 'GiB', 'count', 'bar', 'amber',
   'requests.aliyun.com/gpu-mem', ARRAY['alibabacloud.com/gpu-card-model', 'nvidia.com/gpu.product'],
   'Aliyun ACK shared GPU memory allocation (GiB)', 45, true, true),

  ('builtin-aliyun-gpu-count', 'aliyun.com/gpu-count', 'exact', 'Aliyun Shared GPU Count', '阿里云共享 GPU 卡数', 'ACK-GPU',
   'accelerator', 'aliyun', 'Card', 'count', 'slot', 'amber',
   'requests.aliyun.com/gpu-count', ARRAY['alibabacloud.com/gpu-card-model'],
   'Aliyun ACK shared GPU device count', 46, true, true),

  ('builtin-aliyun-gpu-core', 'aliyun.com/gpu-core.percentage', 'exact', 'Aliyun Shared GPU Core', '阿里云共享 GPU 算力', 'ACK-Core',
   'accelerator', 'aliyun', '%', 'percent', 'bar', 'amber',
   'requests.aliyun.com/gpu-core.percentage', ARRAY['alibabacloud.com/gpu-card-model'],
   'Aliyun ACK shared GPU compute core share (%)', 47, true, true),

  ('builtin-tencent-vcuda-core', 'tencent.com/vcuda-core', 'exact', 'Tencent qGPU Core', '腾讯云 qGPU 算力', 'qGPU-Core',
   'accelerator', 'tencent', '%', 'percent', 'bar', 'sky',
   'requests.tencent.com/vcuda-core', ARRAY['nvidia.com/gpu.product'],
   'Tencent TKE qGPU / vCUDA compute core quota (100 = 1 full GPU)', 50, true, true),

  ('builtin-tencent-vcuda-memory', 'tencent.com/vcuda-memory', 'exact', 'Tencent qGPU Memory', '腾讯云 qGPU 显存', 'qGPU-Mem',
   'accelerator', 'tencent', '256MiB', 'count', 'bar', 'sky',
   'requests.tencent.com/vcuda-memory', ARRAY['nvidia.com/gpu.product'],
   'Tencent TKE qGPU / vCUDA memory slices (unit: 256MiB)', 51, true, true),

  ('builtin-google-tpu', 'google.com/tpu', 'exact', 'Google Cloud TPU', 'Google Cloud TPU', 'TPU',
   'accelerator', 'google', 'Chip', 'count', 'slot', 'emerald',
   'requests.google.com/tpu', ARRAY['cloud.google.com/gke-tpu-accelerator', 'cloud.google.com/gke-tpu-topology'],
   'Google Cloud TPU accelerator chips', 55, true, true),

  ('builtin-aws-neuron', 'aws.amazon.com/neuron', 'prefix', 'AWS Neuron Accelerator', 'AWS Neuron 加速芯片', 'Neuron',
   'accelerator', 'aws', 'Core', 'count', 'slot', 'amber',
   '', ARRAY['node.kubernetes.io/instance-type'],
   'AWS Inferentia / Trainium Neuron cores & devices', 56, true, true),

  ('builtin-habana-gaudi', 'habana.ai/gaudi', 'exact', 'Intel Gaudi Accelerator', 'Intel Gaudi 加速卡', 'Gaudi',
   'accelerator', 'intel', 'Card', 'count', 'slot', 'sky',
   'requests.habana.ai/gaudi', ARRAY['habana.ai/gaudi.product'],
   'Intel Habana Gaudi AI accelerator', 57, true, true),

  ('builtin-xilinx-fpga', 'xilinx.com/fpga', 'prefix', 'AMD/Xilinx FPGA', 'Xilinx FPGA 加速卡', 'FPGA',
   'accelerator', 'amd', 'Card', 'count', 'slot', 'indigo',
   '', ARRAY['xilinx.com/fpga.product'],
   'Xilinx FPGA device plugin extended resources', 58, true, true),

  -- ==================== Network (RDMA / InfiniBand / SR-IOV / ENI / EFA) ====================
  ('builtin-rdma-hca', 'rdma/hca', 'exact', 'RDMA HCA', 'RDMA 高速网卡 (HCA)', 'RDMA',
   'network', 'rdma', 'Port', 'count', 'slot', 'cyan',
   'requests.rdma/hca', ARRAY['feature.node.kubernetes.io/network-rdma.capable', 'feature.node.kubernetes.io/network-rdma.available'],
   'RDMA / InfiniBand Host Channel Adapter exposed by k8s-rdma-shared-dev-plugin', 110, true, true),

  ('builtin-rdma-shared', 'rdma/rdma_shared_device', 'prefix', 'RDMA Shared Device', 'RDMA 共享通道', 'RDMA-Shr',
   'network', 'rdma', 'Chan', 'count', 'bar', 'cyan',
   '', ARRAY['feature.node.kubernetes.io/network-rdma.capable'],
   'Shared RDMA device channels for distributed AI training', 112, true, true),

  ('builtin-rdma-generic', 'rdma/', 'prefix', 'RDMA Network Device', 'RDMA 网络设备', 'RDMA',
   'network', 'rdma', 'Dev', 'count', 'slot', 'cyan',
   '', ARRAY['feature.node.kubernetes.io/network-rdma.capable'],
   'Generic RDMA device plugin resource prefix', 119, true, true),

  ('builtin-mellanox-net', 'mellanox.com/', 'prefix', 'NVIDIA Mellanox NIC', 'Mellanox 高速网卡', 'Mellanox',
   'network', 'mellanox', 'Port', 'count', 'slot', 'cyan',
   '', ARRAY['feature.node.kubernetes.io/network-sriov.capable'],
   'Mellanox InfiniBand / RoCE / SR-IOV NIC resources', 120, true, true),

  ('builtin-nvidia-roce', 'nvidia.com/roce', 'prefix', 'NVIDIA RoCE NIC', 'NVIDIA RoCE 网卡', 'RoCE',
   'network', 'nvidia', 'Port', 'count', 'slot', 'cyan',
   '', ARRAY['feature.node.kubernetes.io/network-rdma.capable'],
   'NVIDIA RoCEv2 RDMA network interface resources', 122, true, true),

  ('builtin-intel-sriov', 'intel.com/sriov', 'prefix', 'Intel SR-IOV VF', 'Intel SR-IOV 虚拟网卡', 'SR-IOV',
   'network', 'intel', 'VF', 'count', 'slot', 'cyan',
   '', ARRAY['feature.node.kubernetes.io/network-sriov.capable'],
   'Intel SR-IOV network Virtual Functions', 125, true, true),

  ('builtin-openshift-sriov', 'openshift.io/sriov', 'prefix', 'SR-IOV Network VF', 'SR-IOV 虚拟网卡', 'SR-IOV',
   'network', 'openshift', 'VF', 'count', 'slot', 'cyan',
   '', ARRAY['feature.node.kubernetes.io/network-sriov.capable'],
   'SR-IOV Network Operator Virtual Functions', 126, true, true),

  ('builtin-aliyun-eni-ip', 'aliyun/eni-ip', 'exact', 'Aliyun ENI IP', '阿里云 Terway ENI IP', 'ENI-IP',
   'network', 'aliyun', 'IP', 'count', 'bar', 'sky',
   'requests.aliyun/eni-ip', ARRAY['topology.kubernetes.io/zone'],
   'Aliyun Terway shared ENI Pod IP pool capacity', 130, true, true),

  ('builtin-aliyun-erdma', 'aliyun/erdma', 'exact', 'Aliyun eRDMA', '阿里云 eRDMA 网卡', 'eRDMA',
   'network', 'aliyun', 'Dev', 'count', 'slot', 'cyan',
   'requests.aliyun/erdma', ARRAY['alibabacloud.com/erdma'],
   'Aliyun Elastic RDMA (eRDMA) device resource', 131, true, true),

  ('builtin-aws-pod-eni', 'vpc.amazonaws.com/pod-eni', 'exact', 'AWS VPC Pod ENI', 'AWS 弹性网卡 (Pod ENI)', 'Pod-ENI',
   'network', 'aws', 'ENI', 'count', 'bar', 'sky',
   'requests.vpc.amazonaws.com/pod-eni', ARRAY['vpc.amazonaws.com/has-trunk-attached'],
   'AWS VPC CNI branch ENI for security-groups-for-pods', 135, true, true),

  ('builtin-aws-efa', 'vpc.amazonaws.com/efa', 'exact', 'AWS EFA Adapter', 'AWS EFA 高性能网卡', 'EFA',
   'network', 'aws', 'Dev', 'count', 'slot', 'cyan',
   'requests.vpc.amazonaws.com/efa', ARRAY['node.kubernetes.io/instance-type'],
   'AWS Elastic Fabric Adapter for HPC / ML networking', 136, true, true),

  ('builtin-tencent-eni-ip', 'tke.cloud.tencent.com/eni-ip', 'exact', 'Tencent TKE ENI IP', '腾讯云 TKE 弹性网卡 IP', 'ENI-IP',
   'network', 'tencent', 'IP', 'count', 'bar', 'sky',
   'requests.tke.cloud.tencent.com/eni-ip', ARRAY['topology.kubernetes.io/zone'],
   'Tencent TKE VPC-CNI shared ENI IP allocation', 140, true, true),

  ('builtin-tencent-direct-eni', 'tke.cloud.tencent.com/direct-eni', 'exact', 'Tencent Direct ENI', '腾讯云独占弹性网卡', 'Direct-ENI',
   'network', 'tencent', 'ENI', 'count', 'slot', 'sky',
   'requests.tke.cloud.tencent.com/direct-eni', ARRAY['topology.kubernetes.io/zone'],
   'Tencent TKE dedicated ENI network interface', 141, true, true),

  ('builtin-multus-cni', 'k8s.v1.cni.cncf.io/', 'prefix', 'Multus Network Device', 'Multus 附加网卡设备', 'Multus',
   'network', 'kubernetes', 'Dev', 'count', 'slot', 'cyan',
   '', ARRAY[]::text[],
   'Multus CNI NetworkAttachmentDefinition associated device resources', 145, true, true),

  -- ==================== Memory (Hugepages) ====================
  ('builtin-hugepages-2mi', 'hugepages-2Mi', 'exact', 'Hugepages 2Mi', '大页内存 (2Mi)', 'HP-2Mi',
   'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald',
   'requests.hugepages-2Mi', ARRAY[]::text[],
   'Linux 2MiB transparent/explicit Hugepages memory pool', 210, true, true),

  ('builtin-hugepages-1gi', 'hugepages-1Gi', 'exact', 'Hugepages 1Gi', '大页内存 (1Gi)', 'HP-1Gi',
   'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald',
   'requests.hugepages-1Gi', ARRAY[]::text[],
   'Linux 1GiB Hugepages memory pool for databases & DPDK', 211, true, true),

  ('builtin-hugepages-generic', 'hugepages-', 'prefix', 'Hugepages', '大页内存', 'Hugepages',
   'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald',
   '', ARRAY[]::text[],
   'Generic Linux Hugepages memory pool', 219, true, true),

  -- ==================== Storage (Ephemeral / Local / Attachable) ====================
  ('builtin-ephemeral-storage', 'ephemeral-storage', 'exact', 'Ephemeral Storage', '节点临时存储', 'Eph-Disk',
   'storage', 'kubernetes', 'Bytes', 'bytes', 'bar', 'amber',
   'requests.ephemeral-storage', ARRAY[]::text[],
   'Node local ephemeral storage for container writable layers, logs and emptyDir', 310, true, true),

  ('builtin-attachable-volumes', 'attachable-volumes-', 'prefix', 'Attachable Volumes', '可挂载云盘槽位', 'Attach-Vol',
   'storage', 'kubernetes', 'Vol', 'count', 'bar', 'amber',
   '', ARRAY[]::text[],
   'Node CSI / cloud provider attachable block volume slot limit', 315, true, true),

  ('builtin-topolvm', 'topolvm.io/', 'prefix', 'TopoLVM Local Storage', 'TopoLVM 本地存储池', 'TopoLVM',
   'storage', 'topolvm', 'Bytes', 'bytes', 'bar', 'amber',
   '', ARRAY[]::text[],
   'TopoLVM capacity-aware local LVM storage', 320, true, true),

  ('builtin-openebs', 'openebs.io/', 'prefix', 'OpenEBS Storage', 'OpenEBS 本地存储', 'OpenEBS',
   'storage', 'openebs', 'Bytes', 'bytes', 'bar', 'amber',
   '', ARRAY[]::text[],
   'OpenEBS local storage extended resource', 321, true, true),

  -- ==================== Other (Kernel / Virtualization Devices) ====================
  ('builtin-squat-device', 'squat.ai/', 'prefix', 'Generic Host Device', '通用宿主机设备', 'Device',
   'other', 'kubernetes', 'Dev', 'count', 'slot', 'slate',
   '', ARRAY[]::text[],
   'Generic device plugin exposed host devices (e.g. /dev/fuse, /dev/tun)', 410, true, true),

  ('builtin-kubevirt-device', 'devices.kubevirt.io/', 'prefix', 'KubeVirt Device', 'KubeVirt 虚拟化设备', 'KubeVirt',
   'other', 'kubevirt', 'Dev', 'count', 'slot', 'slate',
   '', ARRAY[]::text[],
   'KubeVirt KVM / TUN / vhost-net / PCI passthrough devices', 415, true, true)
ON CONFLICT (resource_key) DO NOTHING;
