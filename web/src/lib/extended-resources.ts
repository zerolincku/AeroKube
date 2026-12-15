import type {
  ExtendedResourceCategory,
  ExtendedResourceColorTone,
  ExtendedResourceDefinition,
  ExtendedResourceDisplayMode,
  ExtendedResourceValueFormat,
} from '@/api/modules/resourceCatalog';
import { calcQuantityPercent, formatExtendedQuantity, parseK8sQuantity } from './k8s-quantity';

export const EXTENDED_RESOURCE_CATEGORIES: ExtendedResourceCategory[] = [
  'accelerator',
  'network',
  'memory',
  'storage',
  'other',
];

export const CATEGORY_SORT_WEIGHT: Record<ExtendedResourceCategory, number> = {
  accelerator: 1,
  network: 2,
  memory: 3,
  storage: 4,
  other: 5,
};

export function categoryLabelKey(category: ExtendedResourceCategory): string {
  switch (category) {
    case 'accelerator':
      return 'resourceCatalog.categories.accelerator';
    case 'network':
      return 'resourceCatalog.categories.network';
    case 'memory':
      return 'resourceCatalog.categories.memory';
    case 'storage':
      return 'resourceCatalog.categories.storage';
    default:
      return 'resourceCatalog.categories.other';
  }
}

function builtinDef(
  id: string,
  resource_key: string,
  match_type: 'exact' | 'prefix',
  display_name: string,
  display_name_zh: string,
  short_name: string,
  category: ExtendedResourceCategory,
  vendor: string,
  unit: string,
  value_format: ExtendedResourceValueFormat,
  display_mode: ExtendedResourceDisplayMode,
  color_tone: ExtendedResourceColorTone,
  quota_key: string,
  node_label_keys: string[],
  description: string,
  sort_order: number,
): ExtendedResourceDefinition {
  return {
    id, resource_key, match_type, display_name, display_name_zh, short_name,
    category, vendor, unit, value_format, display_mode, color_tone,
    quota_key, node_label_keys, description, sort_order,
    builtin: true, enabled: true, version: 1,
  };
}

/**
 * Fallback built-in catalog mirroring database migration 000021.
 * Used before the API responds or in isolated component tests.
 */
export const BUILTIN_EXTENDED_RESOURCES: ExtendedResourceDefinition[] = [
  // Accelerators
  builtinDef('builtin-nvidia-gpu', 'nvidia.com/gpu', 'exact', 'NVIDIA GPU', 'NVIDIA GPU 显卡', 'NV-GPU', 'accelerator', 'nvidia', 'Card', 'count', 'slot', 'violet', 'requests.nvidia.com/gpu', ['nvidia.com/gpu.product', 'nvidia.com/gpu.memory', 'nvidia.com/gpu.family', 'accelerator'], 'NVIDIA CUDA GPU exposed by nvidia-device-plugin / GPU Operator', 10),
  builtinDef('builtin-nvidia-mig', 'nvidia.com/mig-', 'prefix', 'NVIDIA MIG Slice', 'NVIDIA MIG 切分实例', 'NV-MIG', 'accelerator', 'nvidia', 'Slice', 'count', 'slot', 'violet', '', ['nvidia.com/gpu.product', 'nvidia.com/mig.config'], 'NVIDIA MIG hardware-isolated slices', 12),
  builtinDef('builtin-nvidia-vgpu', 'nvidia.com/vgpu', 'exact', 'NVIDIA vGPU (HAMi)', 'NVIDIA vGPU 虚拟卡', 'vGPU', 'accelerator', 'hami', 'vGPU', 'count', 'slot', 'violet', 'requests.nvidia.com/vgpu', ['nvidia.com/gpu.product'], 'Virtualized GPU device (HAMi)', 14),
  builtinDef('builtin-nvidia-gpumem', 'nvidia.com/gpumem', 'exact', 'NVIDIA vGPU Memory', 'NVIDIA vGPU 显存', 'vGPU-Mem', 'accelerator', 'hami', 'MiB', 'mib', 'bar', 'violet', 'requests.nvidia.com/gpumem', ['nvidia.com/gpu.product'], 'Fractional GPU memory allocation in MiB (HAMi)', 15),
  builtinDef('builtin-nvidia-gpucores', 'nvidia.com/gpucores', 'exact', 'NVIDIA vGPU Cores', 'NVIDIA vGPU 算力占比', 'vGPU-Core', 'accelerator', 'hami', '%', 'percent', 'bar', 'violet', 'requests.nvidia.com/gpucores', ['nvidia.com/gpu.product'], 'Fractional GPU compute core share (%)', 16),
  builtinDef('builtin-amd-gpu', 'amd.com/gpu', 'exact', 'AMD GPU', 'AMD GPU 显卡', 'AMD-GPU', 'accelerator', 'amd', 'Card', 'count', 'slot', 'rose', 'requests.amd.com/gpu', ['amd.com/gpu.product-name', 'beta.amd.com/gpu.product-name', 'accelerator'], 'AMD ROCm GPU', 20),
  builtinDef('builtin-intel-gpu', 'intel.com/gpu', 'exact', 'Intel GPU', 'Intel GPU 显卡', 'Intel-GPU', 'accelerator', 'intel', 'Card', 'count', 'slot', 'sky', 'requests.intel.com/gpu', ['intel.feature.node.kubernetes.io/gpu', 'accelerator'], 'Intel GPU', 25),
  builtinDef('builtin-intel-i915', 'gpu.intel.com/i915', 'exact', 'Intel i915 GPU', 'Intel i915 核显/独显', 'i915', 'accelerator', 'intel', 'Card', 'count', 'slot', 'sky', 'requests.gpu.intel.com/i915', ['intel.feature.node.kubernetes.io/gpu'], 'Intel i915 GPU', 26),
  builtinDef('builtin-huawei-ascend', 'huawei.com/Ascend', 'prefix', 'Huawei Ascend NPU', '华为昇腾 NPU', 'Ascend', 'accelerator', 'huawei', 'Card', 'count', 'slot', 'rose', '', ['accelerator/huawei-npu', 'huawei.com/npu.product', 'host-arch'], 'Huawei Ascend AI NPU', 30),
  builtinDef('builtin-huawei-ascend-lower', 'huawei.com/ascend', 'prefix', 'Huawei Ascend NPU', '华为昇腾 NPU', 'Ascend', 'accelerator', 'huawei', 'Card', 'count', 'slot', 'rose', '', ['accelerator/huawei-npu', 'huawei.com/npu.product'], 'Huawei Ascend AI NPU', 31),
  builtinDef('builtin-cambricon-mlu', 'cambricon.com/mlu', 'prefix', 'Cambricon MLU', '寒武纪 MLU 加速卡', 'MLU', 'accelerator', 'cambricon', 'Card', 'count', 'slot', 'indigo', '', ['cambricon.com/mlu.product'], 'Cambricon MLU AI accelerator', 35),
  builtinDef('builtin-enflame-gcu', 'enflame.com/gcu', 'prefix', 'Enflame GCU', '燧原 GCU 加速卡', 'GCU', 'accelerator', 'enflame', 'Card', 'count', 'slot', 'indigo', '', ['enflame.com/gcu.product'], 'Enflame GCU AI accelerator', 36),
  builtinDef('builtin-iluvatar-gpu', 'iluvatar.ai/gpu', 'exact', 'Iluvatar Corex GPU', '天数智芯 GPU', 'Iluvatar', 'accelerator', 'iluvatar', 'Card', 'count', 'slot', 'indigo', 'requests.iluvatar.ai/gpu', ['iluvatar.ai/gpu.product'], 'Iluvatar Corex GPGPU', 37),
  builtinDef('builtin-mthreads-vgpu', 'mthreads.com/', 'prefix', 'Moore Threads GPU', '摩尔线程 GPU', 'MThreads', 'accelerator', 'mthreads', 'Card', 'count', 'slot', 'indigo', '', ['mthreads.com/gpu.product'], 'Moore Threads GPU / vGPU', 38),
  builtinDef('builtin-hygon-dcu', 'hygon.com/dcu', 'prefix', 'Hygon DCU', '海光 DCU 加速卡', 'DCU', 'accelerator', 'hygon', 'Card', 'count', 'slot', 'indigo', '', ['hygon.com/dcu.product'], 'Hygon DCU accelerator', 39),
  builtinDef('builtin-metax-gpu', 'metax-tech.com/', 'prefix', 'MetaX GPU', '沐曦 GPU', 'MetaX', 'accelerator', 'metax', 'Card', 'count', 'slot', 'indigo', '', ['metax-tech.com/gpu.product'], 'MetaX GPU accelerator', 40),
  builtinDef('builtin-aliyun-gpu-mem', 'aliyun.com/gpu-mem', 'exact', 'Aliyun Shared GPU Mem', '阿里云共享 GPU 显存', 'ACK-VRAM', 'accelerator', 'aliyun', 'GiB', 'count', 'bar', 'amber', 'requests.aliyun.com/gpu-mem', ['alibabacloud.com/gpu-card-model', 'nvidia.com/gpu.product'], 'Aliyun ACK shared GPU memory (GiB)', 45),
  builtinDef('builtin-aliyun-gpu-count', 'aliyun.com/gpu-count', 'exact', 'Aliyun Shared GPU Count', '阿里云共享 GPU 卡数', 'ACK-GPU', 'accelerator', 'aliyun', 'Card', 'count', 'slot', 'amber', 'requests.aliyun.com/gpu-count', ['alibabacloud.com/gpu-card-model'], 'Aliyun ACK shared GPU count', 46),
  builtinDef('builtin-aliyun-gpu-core', 'aliyun.com/gpu-core.percentage', 'exact', 'Aliyun Shared GPU Core', '阿里云共享 GPU 算力', 'ACK-Core', 'accelerator', 'aliyun', '%', 'percent', 'bar', 'amber', 'requests.aliyun.com/gpu-core.percentage', ['alibabacloud.com/gpu-card-model'], 'Aliyun ACK shared GPU compute core (%)', 47),
  builtinDef('builtin-tencent-vcuda-core', 'tencent.com/vcuda-core', 'exact', 'Tencent qGPU Core', '腾讯云 qGPU 算力', 'qGPU-Core', 'accelerator', 'tencent', '%', 'percent', 'bar', 'sky', 'requests.tencent.com/vcuda-core', ['nvidia.com/gpu.product'], 'Tencent TKE qGPU compute core quota', 50),
  builtinDef('builtin-tencent-vcuda-memory', 'tencent.com/vcuda-memory', 'exact', 'Tencent qGPU Memory', '腾讯云 qGPU 显存', 'qGPU-Mem', 'accelerator', 'tencent', '256MiB', 'count', 'bar', 'sky', 'requests.tencent.com/vcuda-memory', ['nvidia.com/gpu.product'], 'Tencent TKE qGPU memory slices', 51),
  builtinDef('builtin-google-tpu', 'google.com/tpu', 'exact', 'Google Cloud TPU', 'Google Cloud TPU', 'TPU', 'accelerator', 'google', 'Chip', 'count', 'slot', 'emerald', 'requests.google.com/tpu', ['cloud.google.com/gke-tpu-accelerator', 'cloud.google.com/gke-tpu-topology'], 'Google Cloud TPU accelerator', 55),
  builtinDef('builtin-aws-neuron', 'aws.amazon.com/neuron', 'prefix', 'AWS Neuron Accelerator', 'AWS Neuron 加速芯片', 'Neuron', 'accelerator', 'aws', 'Core', 'count', 'slot', 'amber', '', ['node.kubernetes.io/instance-type'], 'AWS Inferentia / Trainium Neuron', 56),
  builtinDef('builtin-habana-gaudi', 'habana.ai/gaudi', 'exact', 'Intel Gaudi Accelerator', 'Intel Gaudi 加速卡', 'Gaudi', 'accelerator', 'intel', 'Card', 'count', 'slot', 'sky', 'requests.habana.ai/gaudi', ['habana.ai/gaudi.product'], 'Intel Habana Gaudi AI accelerator', 57),
  builtinDef('builtin-xilinx-fpga', 'xilinx.com/fpga', 'prefix', 'AMD/Xilinx FPGA', 'Xilinx FPGA 加速卡', 'FPGA', 'accelerator', 'amd', 'Card', 'count', 'slot', 'indigo', '', ['xilinx.com/fpga.product'], 'Xilinx FPGA accelerator', 58),

  // Network
  builtinDef('builtin-rdma-hca', 'rdma/hca', 'exact', 'RDMA HCA', 'RDMA 高速网卡 (HCA)', 'RDMA', 'network', 'rdma', 'Port', 'count', 'slot', 'cyan', 'requests.rdma/hca', ['feature.node.kubernetes.io/network-rdma.capable', 'feature.node.kubernetes.io/network-rdma.available'], 'RDMA / InfiniBand Host Channel Adapter', 110),
  builtinDef('builtin-rdma-shared', 'rdma/rdma_shared_device', 'prefix', 'RDMA Shared Device', 'RDMA 共享通道', 'RDMA-Shr', 'network', 'rdma', 'Chan', 'count', 'bar', 'cyan', '', ['feature.node.kubernetes.io/network-rdma.capable'], 'Shared RDMA device channels', 112),
  builtinDef('builtin-rdma-generic', 'rdma/', 'prefix', 'RDMA Network Device', 'RDMA 网络设备', 'RDMA', 'network', 'rdma', 'Dev', 'count', 'slot', 'cyan', '', ['feature.node.kubernetes.io/network-rdma.capable'], 'Generic RDMA device plugin resource', 119),
  builtinDef('builtin-mellanox-net', 'mellanox.com/', 'prefix', 'NVIDIA Mellanox NIC', 'Mellanox 高速网卡', 'Mellanox', 'network', 'mellanox', 'Port', 'count', 'slot', 'cyan', '', ['feature.node.kubernetes.io/network-sriov.capable'], 'Mellanox InfiniBand / RoCE / SR-IOV NIC', 120),
  builtinDef('builtin-nvidia-roce', 'nvidia.com/roce', 'prefix', 'NVIDIA RoCE NIC', 'NVIDIA RoCE 网卡', 'RoCE', 'network', 'nvidia', 'Port', 'count', 'slot', 'cyan', '', ['feature.node.kubernetes.io/network-rdma.capable'], 'NVIDIA RoCEv2 RDMA interface', 122),
  builtinDef('builtin-intel-sriov', 'intel.com/sriov', 'prefix', 'Intel SR-IOV VF', 'Intel SR-IOV 虚拟网卡', 'SR-IOV', 'network', 'intel', 'VF', 'count', 'slot', 'cyan', '', ['feature.node.kubernetes.io/network-sriov.capable'], 'Intel SR-IOV Virtual Functions', 125),
  builtinDef('builtin-openshift-sriov', 'openshift.io/sriov', 'prefix', 'SR-IOV Network VF', 'SR-IOV 虚拟网卡', 'SR-IOV', 'network', 'openshift', 'VF', 'count', 'slot', 'cyan', '', ['feature.node.kubernetes.io/network-sriov.capable'], 'SR-IOV Network Operator Virtual Functions', 126),
  builtinDef('builtin-aliyun-eni-ip', 'aliyun/eni-ip', 'exact', 'Aliyun ENI IP', '阿里云 Terway ENI IP', 'ENI-IP', 'network', 'aliyun', 'IP', 'count', 'bar', 'sky', 'requests.aliyun/eni-ip', ['topology.kubernetes.io/zone'], 'Aliyun Terway shared ENI Pod IP pool', 130),
  builtinDef('builtin-aliyun-erdma', 'aliyun/erdma', 'exact', 'Aliyun eRDMA', '阿里云 eRDMA 网卡', 'eRDMA', 'network', 'aliyun', 'Dev', 'count', 'slot', 'cyan', 'requests.aliyun/erdma', ['alibabacloud.com/erdma'], 'Aliyun Elastic RDMA (eRDMA)', 131),
  builtinDef('builtin-aws-pod-eni', 'vpc.amazonaws.com/pod-eni', 'exact', 'AWS VPC Pod ENI', 'AWS 弹性网卡 (Pod ENI)', 'Pod-ENI', 'network', 'aws', 'ENI', 'count', 'bar', 'sky', 'requests.vpc.amazonaws.com/pod-eni', ['vpc.amazonaws.com/has-trunk-attached'], 'AWS VPC CNI branch ENI', 135),
  builtinDef('builtin-aws-efa', 'vpc.amazonaws.com/efa', 'exact', 'AWS EFA Adapter', 'AWS EFA 高性能网卡', 'EFA', 'network', 'aws', 'Dev', 'count', 'slot', 'cyan', 'requests.vpc.amazonaws.com/efa', ['node.kubernetes.io/instance-type'], 'AWS Elastic Fabric Adapter', 136),
  builtinDef('builtin-tencent-eni-ip', 'tke.cloud.tencent.com/eni-ip', 'exact', 'Tencent TKE ENI IP', '腾讯云 TKE 弹性网卡 IP', 'ENI-IP', 'network', 'tencent', 'IP', 'count', 'bar', 'sky', 'requests.tke.cloud.tencent.com/eni-ip', ['topology.kubernetes.io/zone'], 'Tencent TKE VPC-CNI ENI IP pool', 140),
  builtinDef('builtin-tencent-direct-eni', 'tke.cloud.tencent.com/direct-eni', 'exact', 'Tencent Direct ENI', '腾讯云独占弹性网卡', 'Direct-ENI', 'network', 'tencent', 'ENI', 'count', 'slot', 'sky', 'requests.tke.cloud.tencent.com/direct-eni', ['topology.kubernetes.io/zone'], 'Tencent TKE dedicated ENI', 141),
  builtinDef('builtin-multus-cni', 'k8s.v1.cni.cncf.io/', 'prefix', 'Multus Network Device', 'Multus 附加网卡设备', 'Multus', 'network', 'kubernetes', 'Dev', 'count', 'slot', 'cyan', '', [], 'Multus CNI attached device resources', 145),

  // Memory
  builtinDef('builtin-hugepages-2mi', 'hugepages-2Mi', 'exact', 'Hugepages 2Mi', '大页内存 (2Mi)', 'HP-2Mi', 'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald', 'requests.hugepages-2Mi', [], 'Linux 2MiB Hugepages memory pool', 210),
  builtinDef('builtin-hugepages-1gi', 'hugepages-1Gi', 'exact', 'Hugepages 1Gi', '大页内存 (1Gi)', 'HP-1Gi', 'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald', 'requests.hugepages-1Gi', [], 'Linux 1GiB Hugepages memory pool', 211),
  builtinDef('builtin-hugepages-generic', 'hugepages-', 'prefix', 'Hugepages', '大页内存', 'Hugepages', 'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald', '', [], 'Generic Linux Hugepages memory pool', 219),

  // Storage
  builtinDef('builtin-ephemeral-storage', 'ephemeral-storage', 'exact', 'Ephemeral Storage', '节点临时存储', 'Eph-Disk', 'storage', 'kubernetes', 'Bytes', 'bytes', 'bar', 'amber', 'requests.ephemeral-storage', [], 'Node local ephemeral storage', 310),
  builtinDef('builtin-attachable-volumes', 'attachable-volumes-', 'prefix', 'Attachable Volumes', '可挂载云盘槽位', 'Attach-Vol', 'storage', 'kubernetes', 'Vol', 'count', 'bar', 'amber', '', [], 'Attachable block volume slots', 315),
  builtinDef('builtin-topolvm', 'topolvm.io/', 'prefix', 'TopoLVM Local Storage', 'TopoLVM 本地存储池', 'TopoLVM', 'storage', 'topolvm', 'Bytes', 'bytes', 'bar', 'amber', '', [], 'TopoLVM local storage', 320),
  builtinDef('builtin-openebs', 'openebs.io/', 'prefix', 'OpenEBS Storage', 'OpenEBS 本地存储', 'OpenEBS', 'storage', 'openebs', 'Bytes', 'bytes', 'bar', 'amber', '', [], 'OpenEBS local storage', 321),

  // Other
  builtinDef('builtin-squat-device', 'squat.ai/', 'prefix', 'Generic Host Device', '通用宿主机设备', 'Device', 'other', 'kubernetes', 'Dev', 'count', 'slot', 'slate', '', [], 'Generic host device plugin resource', 410),
  builtinDef('builtin-kubevirt-device', 'devices.kubevirt.io/', 'prefix', 'KubeVirt Device', 'KubeVirt 虚拟化设备', 'KubeVirt', 'other', 'kubevirt', 'Dev', 'count', 'slot', 'slate', '', [], 'KubeVirt host/virtualization device', 415),
];

export interface ResolvedExtendedResource {
  key: string;
  baseKey: string;
  matched: boolean;
  definition: ExtendedResourceDefinition;
  displayName: string;
  shortName: string;
  hardwareModel?: string;
}

/**
 * Strip ResourceQuota prefixes (`requests.` / `limits.`) so quota keys match the base resource catalog cleanly.
 */
export function stripQuotaResourcePrefix(resourceKey: string): { baseKey: string; scope: 'requests' | 'limits' | '' } {
  if (resourceKey.startsWith('requests.')) return { baseKey: resourceKey.slice('requests.'.length), scope: 'requests' };
  if (resourceKey.startsWith('limits.')) return { baseKey: resourceKey.slice('limits.'.length), scope: 'limits' };
  return { baseKey: resourceKey, scope: '' };
}

function inferFallbackDefinition(key: string): ExtendedResourceDefinition {
  const lower = key.toLowerCase();
  const suffix = key.split('/').pop() || key;
  const vendor = key.includes('/') ? key.split('/')[0].split('.')[0] : '';

  let category: ExtendedResourceCategory = 'other';
  let value_format: ExtendedResourceValueFormat = 'count';
  let display_mode: ExtendedResourceDisplayMode = 'slot';
  let color_tone: ExtendedResourceColorTone = 'slate';
  let unit = '';

  if (/(gpu|npu|tpu|vgpu|mig-|fpga|mlu|gcu|dcu|neuron|gaudi|ascend)/i.test(lower)) {
    category = 'accelerator';
    color_tone = 'violet';
    if (/(mem|vram)/i.test(lower)) {
      value_format = 'mib';
      display_mode = 'bar';
      unit = 'MiB';
    } else if (/(core|percent)/i.test(lower)) {
      value_format = 'percent';
      display_mode = 'bar';
      unit = '%';
    }
  } else if (/(rdma|sriov|eni|efa|roce|infiniband|mellanox|net|nic|cni)/i.test(lower)) {
    category = 'network';
    color_tone = 'cyan';
    if (/(ip|eni)/i.test(lower)) display_mode = 'bar';
  } else if (lower.startsWith('hugepages-')) {
    category = 'memory';
    value_format = 'bytes';
    display_mode = 'bar';
    color_tone = 'emerald';
    unit = 'Bytes';
  } else if (/(storage|volume|disk|nvme|lvm|ebs|ssd)/i.test(lower)) {
    category = 'storage';
    value_format = lower.includes('volume') ? 'count' : 'bytes';
    display_mode = 'bar';
    color_tone = 'amber';
  }

  const shortName = suffix.length > 16 ? suffix.slice(0, 16) : suffix;
  return {
    id: `fallback:${key}`,
    resource_key: key,
    match_type: 'exact',
    display_name: key,
    display_name_zh: key,
    short_name: shortName,
    category,
    vendor,
    unit,
    value_format,
    display_mode,
    color_tone,
    quota_key: `requests.${key}`,
    node_label_keys: [],
    description: '',
    sort_order: 900,
    builtin: false,
    enabled: true,
    version: 1,
  };
}

export function extractHardwareModelFromLabels(
  def: ExtendedResourceDefinition,
  labels?: Record<string, string>,
): string | undefined {
  if (!labels || !def.node_label_keys?.length) return undefined;
  const parts: string[] = [];
  for (const labelKey of def.node_label_keys) {
    const val = labels[labelKey]?.trim();
    if (!val || val === 'true' || val === 'false') continue;
    // Special formatting for NVIDIA GPU memory label (value in MiB)
    if (labelKey === 'nvidia.com/gpu.memory' && /^\d+$/.test(val)) {
      const mib = Number.parseInt(val, 10);
      parts.push(mib >= 1024 ? `${Math.round(mib / 1024)}GB` : `${mib}MiB`);
    } else if (!parts.includes(val)) {
      parts.push(val);
    }
    if (parts.length >= 2) break;
  }
  return parts.length > 0 ? parts.join(' · ') : undefined;
}

export function resolveExtendedResource(
  rawKey: string,
  catalog: ExtendedResourceDefinition[],
  lang = 'en',
  nodeLabels?: Record<string, string>,
): ResolvedExtendedResource {
  const { baseKey } = stripQuotaResourcePrefix(rawKey);
  const active = catalog.filter((d) => d.enabled);

  // 1. Exact match (case-sensitive first, then case-insensitive)
  let found = active.find((d) => d.match_type === 'exact' && d.resource_key === baseKey);
  if (!found) {
    const lower = baseKey.toLowerCase();
    found = active.find((d) => d.match_type === 'exact' && d.resource_key.toLowerCase() === lower);
  }

  // 2. Longest prefix match
  if (!found) {
    let bestLen = -1;
    for (const d of active) {
      if (d.match_type !== 'prefix') continue;
      if (baseKey.startsWith(d.resource_key) && d.resource_key.length > bestLen) {
        found = d;
        bestLen = d.resource_key.length;
      }
    }
  }

  const matched = Boolean(found);
  const def = found ?? inferFallbackDefinition(baseKey);
  const isZh = lang.toLowerCase().startsWith('zh');
  let displayName = (isZh && def.display_name_zh) ? def.display_name_zh : def.display_name;
  let shortName = def.short_name || baseKey.split('/').pop() || baseKey;

  // For prefix matches like `nvidia.com/mig-1g.10gb` or `huawei.com/Ascend910`, append the distinct suffix so items don't collide!
  if (matched && def.match_type === 'prefix') {
    const suffix = baseKey.slice(def.resource_key.length).replace(/^[-_/]+/, '');
    if (suffix) {
      displayName = `${displayName} (${suffix})`;
      shortName = suffix.length <= 12 ? `${shortName}:${suffix}` : shortName;
    }
  }

  return {
    key: rawKey,
    baseKey,
    matched,
    definition: def,
    displayName,
    shortName,
    hardwareModel: extractHardwareModelFromLabels(def, nodeLabels),
  };
}

export interface ExtendedResourceAllocationItem {
  key: string;
  resolved: ResolvedExtendedResource;
  requested: string;
  allocatable: string;
  capacity: string;
  requestedFormatted: string;
  allocatableFormatted: string;
  capacityFormatted: string;
  percent: number;
  requestedNum: number;
  allocatableNum: number;
}

export function buildExtendedAllocations(
  opts: {
    capacity?: Record<string, string>;
    allocatable?: Record<string, string>;
    requested?: Record<string, string>;
    nodeLabels?: Record<string, string>;
    includeEphemeralStorage?: { allocatableBytes: number; capacityBytes: number; requestedBytes?: number };
  },
  catalog: ExtendedResourceDefinition[],
  lang = 'en',
): ExtendedResourceAllocationItem[] {
  const keys = new Set<string>([
    ...Object.keys(opts.capacity ?? {}),
    ...Object.keys(opts.allocatable ?? {}),
    ...Object.keys(opts.requested ?? {}),
  ]);

  const items: ExtendedResourceAllocationItem[] = Array.from(keys).map((k) => {
    const resolved = resolveExtendedResource(k, catalog, lang, opts.nodeLabels);
    const fmt = resolved.definition.value_format;
    const unit = resolved.definition.unit;
    const requested = opts.requested?.[k] ?? '0';
    const allocatable = opts.allocatable?.[k] ?? opts.capacity?.[k] ?? '0';
    const capacity = opts.capacity?.[k] ?? allocatable;
    return {
      key: k,
      resolved,
      requested,
      allocatable,
      capacity,
      requestedFormatted: formatExtendedQuantity(requested, fmt, unit),
      allocatableFormatted: formatExtendedQuantity(allocatable, fmt, unit),
      capacityFormatted: formatExtendedQuantity(capacity, fmt, unit),
      percent: calcQuantityPercent(requested, allocatable),
      requestedNum: parseK8sQuantity(requested) ?? 0,
      allocatableNum: parseK8sQuantity(allocatable) ?? 0,
    };
  });

  if (opts.includeEphemeralStorage && opts.includeEphemeralStorage.capacityBytes > 0 && !keys.has('ephemeral-storage')) {
    const { allocatableBytes, capacityBytes, requestedBytes = 0 } = opts.includeEphemeralStorage;
    const resolved = resolveExtendedResource('ephemeral-storage', catalog, lang, opts.nodeLabels);
    const fmt = resolved.definition.value_format;
    const unit = resolved.definition.unit;
    const reqStr = String(requestedBytes);
    const allocStr = String(allocatableBytes);
    const capStr = String(capacityBytes);
    items.push({
      key: 'ephemeral-storage',
      resolved,
      requested: reqStr,
      allocatable: allocStr,
      capacity: capStr,
      requestedFormatted: formatExtendedQuantity(reqStr, fmt, unit),
      allocatableFormatted: formatExtendedQuantity(allocStr, fmt, unit),
      capacityFormatted: formatExtendedQuantity(capStr, fmt, unit),
      percent: calcQuantityPercent(reqStr, allocStr),
      requestedNum: requestedBytes,
      allocatableNum: allocatableBytes,
    });
  }

  return items.sort((a, b) => {
    const catDiff = CATEGORY_SORT_WEIGHT[a.resolved.definition.category] - CATEGORY_SORT_WEIGHT[b.resolved.definition.category];
    if (catDiff !== 0) return catDiff;
    const orderDiff = a.resolved.definition.sort_order - b.resolved.definition.sort_order;
    if (orderDiff !== 0) return orderDiff;
    return a.key.localeCompare(b.key);
  });
}

export function aggregateNodeExtendedResources(
  nodes: Array<{
    extended_capacity?: Record<string, string>;
    extended_allocatable?: Record<string, string>;
    extended_requested?: Record<string, string>;
    labels?: Record<string, string>;
  }>,
  catalog: ExtendedResourceDefinition[],
  lang = 'en',
): Array<ExtendedResourceAllocationItem & { nodeCount: number }> {
  const map = new Map<string, { req: number; alloc: number; cap: number; nodeCount: number; sampleLabels?: Record<string, string> }>();
  for (const n of nodes) {
    const keys = new Set([
      ...Object.keys(n.extended_capacity ?? {}),
      ...Object.keys(n.extended_allocatable ?? {}),
      ...Object.keys(n.extended_requested ?? {}),
    ]);
    for (const k of keys) {
      const alloc = parseK8sQuantity(n.extended_allocatable?.[k] ?? n.extended_capacity?.[k]) ?? 0;
      const cap = parseK8sQuantity(n.extended_capacity?.[k]) ?? alloc;
      const req = parseK8sQuantity(n.extended_requested?.[k]) ?? 0;
      if (alloc <= 0 && cap <= 0 && req <= 0) continue;
      const cur = map.get(k) ?? { req: 0, alloc: 0, cap: 0, nodeCount: 0, sampleLabels: n.labels };
      cur.req += req;
      cur.alloc += alloc;
      cur.cap += cap;
      cur.nodeCount += 1;
      map.set(k, cur);
    }
  }

  const items: Array<ExtendedResourceAllocationItem & { nodeCount: number }> = [];
  for (const [k, agg] of map.entries()) {
    const resolved = resolveExtendedResource(k, catalog, lang, agg.sampleLabels);
    const fmt = resolved.definition.value_format;
    const unit = resolved.definition.unit;
    const reqStr = String(agg.req);
    const allocStr = String(agg.alloc);
    const capStr = String(agg.cap);
    items.push({
      key: k,
      resolved,
      requested: reqStr,
      allocatable: allocStr,
      capacity: capStr,
      requestedFormatted: formatExtendedQuantity(reqStr, fmt, unit),
      allocatableFormatted: formatExtendedQuantity(allocStr, fmt, unit),
      capacityFormatted: formatExtendedQuantity(capStr, fmt, unit),
      percent: calcQuantityPercent(reqStr, allocStr),
      requestedNum: agg.req,
      allocatableNum: agg.alloc,
      nodeCount: agg.nodeCount,
    });
  }

  return items.sort((a, b) => {
    const catDiff = CATEGORY_SORT_WEIGHT[a.resolved.definition.category] - CATEGORY_SORT_WEIGHT[b.resolved.definition.category];
    if (catDiff !== 0) return catDiff;
    const orderDiff = a.resolved.definition.sort_order - b.resolved.definition.sort_order;
    if (orderDiff !== 0) return orderDiff;
    return a.key.localeCompare(b.key);
  });
}

export const COLOR_TONE_STYLES: Record<ExtendedResourceColorTone, {
  badge: string;
  bar: string;
  slotFilled: string;
  slotEmpty: string;
  iconBg: string;
  border: string;
}> = {
  violet: {
    badge: 'border-violet-200 bg-violet-50 text-violet-700 dark:border-violet-900/60 dark:bg-violet-950/40 dark:text-violet-300',
    bar: 'bg-violet-500',
    slotFilled: 'bg-violet-500 dark:bg-violet-400',
    slotEmpty: 'bg-violet-500/15 dark:bg-violet-400/15 border border-violet-500/30',
    iconBg: 'bg-violet-500/10 text-violet-600 dark:text-violet-400',
    border: 'border-violet-500/30',
  },
  cyan: {
    badge: 'border-cyan-200 bg-cyan-50 text-cyan-700 dark:border-cyan-900/60 dark:bg-cyan-950/40 dark:text-cyan-300',
    bar: 'bg-cyan-500',
    slotFilled: 'bg-cyan-500 dark:bg-cyan-400',
    slotEmpty: 'bg-cyan-500/15 dark:bg-cyan-400/15 border border-cyan-500/30',
    iconBg: 'bg-cyan-500/10 text-cyan-600 dark:text-cyan-400',
    border: 'border-cyan-500/30',
  },
  emerald: {
    badge: 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-900/60 dark:bg-emerald-950/40 dark:text-emerald-300',
    bar: 'bg-emerald-500',
    slotFilled: 'bg-emerald-500 dark:bg-emerald-400',
    slotEmpty: 'bg-emerald-500/15 dark:bg-emerald-400/15 border border-emerald-500/30',
    iconBg: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
    border: 'border-emerald-500/30',
  },
  amber: {
    badge: 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-900/60 dark:bg-amber-950/40 dark:text-amber-300',
    bar: 'bg-amber-500',
    slotFilled: 'bg-amber-500 dark:bg-amber-400',
    slotEmpty: 'bg-amber-500/15 dark:bg-amber-400/15 border border-amber-500/30',
    iconBg: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
    border: 'border-amber-500/30',
  },
  sky: {
    badge: 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-900/60 dark:bg-sky-950/40 dark:text-sky-300',
    bar: 'bg-sky-500',
    slotFilled: 'bg-sky-500 dark:bg-sky-400',
    slotEmpty: 'bg-sky-500/15 dark:bg-sky-400/15 border border-sky-500/30',
    iconBg: 'bg-sky-500/10 text-sky-600 dark:text-sky-400',
    border: 'border-sky-500/30',
  },
  rose: {
    badge: 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-900/60 dark:bg-rose-950/40 dark:text-rose-300',
    bar: 'bg-rose-500',
    slotFilled: 'bg-rose-500 dark:bg-rose-400',
    slotEmpty: 'bg-rose-500/15 dark:bg-rose-400/15 border border-rose-500/30',
    iconBg: 'bg-rose-500/10 text-rose-600 dark:text-rose-400',
    border: 'border-rose-500/30',
  },
  indigo: {
    badge: 'border-indigo-200 bg-indigo-50 text-indigo-700 dark:border-indigo-900/60 dark:bg-indigo-950/40 dark:text-indigo-300',
    bar: 'bg-indigo-500',
    slotFilled: 'bg-indigo-500 dark:bg-indigo-400',
    slotEmpty: 'bg-indigo-500/15 dark:bg-indigo-400/15 border border-indigo-500/30',
    iconBg: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400',
    border: 'border-indigo-500/30',
  },
  slate: {
    badge: 'border-slate-200 bg-slate-50 text-slate-700 dark:border-slate-800 dark:bg-slate-900/50 dark:text-slate-300',
    bar: 'bg-slate-500',
    slotFilled: 'bg-slate-500 dark:bg-slate-400',
    slotEmpty: 'bg-slate-500/15 dark:bg-slate-400/15 border border-slate-500/30',
    iconBg: 'bg-slate-500/10 text-slate-600 dark:text-slate-400',
    border: 'border-slate-500/30',
  },
};
