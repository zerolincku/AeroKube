import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { K8sDataTable } from '@/components/k8s/K8sPrimitives';
import { toSortParams, type TableSortState } from '@/lib/table-sort';
import {
  BUILTIN_EXTENDED_RESOURCES,
  aggregateNodeExtendedResources,
  buildExtendedAllocations,
  resolveExtendedResource,
} from '@/lib/extended-resources';
import { calcQuantityPercent, formatExtendedQuantity, parseK8sQuantity } from '@/lib/k8s-quantity';
import { ExtendedResourceMatrix, PodNetworkResourcePanel } from '@/components/clusters/ExtendedResourceWidgets';
import { resourceCatalogApi } from '@/api/modules/resourceCatalog';
import { useResourceCatalogStore } from '@/store/useResourceCatalogStore';

describe('Extended Resource Quantity & Catalog Resolution', () => {
  beforeEach(() => {
    useResourceCatalogStore.setState({ items: BUILTIN_EXTENDED_RESOURCES, loaded: true, loading: false });
  });

  it('parses and formats Kubernetes quantities accurately', () => {
    expect(parseK8sQuantity('4')).toBe(4);
    expect(parseK8sQuantity('500m')).toBeCloseTo(0.5);
    expect(parseK8sQuantity('2Gi')).toBe(2 * 1024 ** 3);
    expect(calcQuantityPercent('2', '8')).toBe(25);
    expect(formatExtendedQuantity('8192', 'mib', 'MiB')).toBe('8 GiB');
    expect(formatExtendedQuantity('50', 'percent', '%')).toBe('50%');
  });

  it('resolves built-in exact, prefix, hardware model labels, and fallback resources', () => {
    const nv = resolveExtendedResource('nvidia.com/gpu', BUILTIN_EXTENDED_RESOURCES, 'zh-CN', {
      'nvidia.com/gpu.product': 'NVIDIA-A100-SXM4-80GB',
      'nvidia.com/gpu.memory': '81920',
    });
    expect(nv.matched).toBe(true);
    expect(nv.shortName).toBe('NV-GPU');
    expect(nv.displayName).toBe('NVIDIA GPU 显卡');
    expect(nv.hardwareModel).toBe('NVIDIA-A100-SXM4-80GB · 80GB');

    const ascend = resolveExtendedResource('huawei.com/Ascend910', BUILTIN_EXTENDED_RESOURCES, 'en');
    expect(ascend.matched).toBe(true);
    expect(ascend.definition.category).toBe('accelerator');
    expect(ascend.shortName).toBe('Ascend:910');
    expect(ascend.displayName).toContain('910');

    const rdma = resolveExtendedResource('rdma/hca', BUILTIN_EXTENDED_RESOURCES, 'en');
    expect(rdma.definition.category).toBe('network');
    expect(rdma.shortName).toBe('RDMA');

    const custom = resolveExtendedResource('acme.io/custom-fpga', BUILTIN_EXTENDED_RESOURCES, 'en');
    expect(custom.matched).toBe(false);
    expect(custom.definition.category).toBe('accelerator');
  });

  it('aggregates node extended resources across nodes without colliding names', () => {
    const items = aggregateNodeExtendedResources(
      [
        {
          extended_capacity: { 'nvidia.com/gpu': '4', 'rdma/hca': '2' },
          extended_allocatable: { 'nvidia.com/gpu': '4', 'rdma/hca': '2' },
          extended_requested: { 'nvidia.com/gpu': '3', 'rdma/hca': '1' },
        },
        {
          extended_capacity: { 'nvidia.com/gpu': '4', 'amd.com/gpu': '2' },
          extended_allocatable: { 'nvidia.com/gpu': '4', 'amd.com/gpu': '2' },
          extended_requested: { 'nvidia.com/gpu': '2', 'amd.com/gpu': '1' },
        },
      ],
      BUILTIN_EXTENDED_RESOURCES,
      'en',
    );
    const byKey = Object.fromEntries(items.map((i) => [i.key, i]));
    expect(byKey['nvidia.com/gpu'].requestedNum).toBe(5);
    expect(byKey['nvidia.com/gpu'].allocatableNum).toBe(8);
    expect(byKey['nvidia.com/gpu'].nodeCount).toBe(2);
    expect(byKey['nvidia.com/gpu'].resolved.shortName).toBe('NV-GPU');
    expect(byKey['amd.com/gpu'].resolved.shortName).toBe('AMD-GPU');
    expect(byKey['rdma/hca'].resolved.shortName).toBe('RDMA');
  });

  it('renders ExtendedResourceMatrix grouped by category and PodNetworkResourcePanel', async () => {
    vi.spyOn(resourceCatalogApi, 'list').mockResolvedValue({ items: BUILTIN_EXTENDED_RESOURCES });
    render(
      <div>
        <ExtendedResourceMatrix
          capacity={{ 'nvidia.com/gpu': '4', 'rdma/hca': '2', 'hugepages-2Mi': '2Gi' }}
          allocatable={{ 'nvidia.com/gpu': '4', 'rdma/hca': '2', 'hugepages-2Mi': '2Gi' }}
          requested={{ 'nvidia.com/gpu': '2', 'rdma/hca': '1', 'hugepages-2Mi': '1Gi' }}
          nodeLabels={{ 'nvidia.com/gpu.product': 'NVIDIA-H800' }}
        />
        <PodNetworkResourcePanel
          info={{
            host_network: true,
            ingress_bandwidth: '10G',
            egress_bandwidth: '10G',
            interfaces: [{ name: 'ai/rdma-net-0', interface: 'net1', ips: ['192.168.10.2'], mac: 'aa:bb:cc:dd:ee:02', pci_address: '0000:81:00.1' }],
          }}
        />
      </div>,
    );

    await waitFor(() => {
      expect(screen.getByText('NVIDIA-H800')).toBeInTheDocument();
      expect(screen.getByText('nvidia.com/gpu')).toBeInTheDocument();
      expect(screen.getByText('rdma/hca')).toBeInTheDocument();
      expect(screen.getByText('hugepages-2Mi')).toBeInTheDocument();
      expect(screen.getByText('Ingress BW: 10G')).toBeInTheDocument();
      expect(screen.getByText('PCI 0000:81:00.1')).toBeInTheDocument();
    });

    const allocs = buildExtendedAllocations(
      {
        allocatable: { 'nvidia.com/gpu': '4' },
        requested: { 'nvidia.com/gpu': '2' },
        includeEphemeralStorage: { allocatableBytes: 100 * 1024 ** 3, capacityBytes: 120 * 1024 ** 3 },
      },
      BUILTIN_EXTENDED_RESOURCES,
      'en',
    );
    expect(allocs.map((a) => a.key)).toEqual(['nvidia.com/gpu', 'ephemeral-storage']);
  });

  it('supports controlled server-side sort cycling in K8sDataTable without client re-sorting', async () => {
    const user = userEvent.setup();
    const changes: Array<TableSortState | null> = [];
    const rows = [
      { id: '2', name: 'beta', restarts: 10 },
      { id: '1', name: 'alpha', restarts: 1 },
    ];
    let currentSort: TableSortState | null = null;
    const { rerender } = render(
      <K8sDataTable
        columns={[
          { header: 'Name', sortKey: 'name', render: (r) => r.name },
          { header: 'Restarts', sortKey: 'restarts', render: (r) => r.restarts },
        ]}
        items={rows}
        rowKey={(r) => r.id}
        loading={false}
        sort={currentSort}
        onSortChange={(next) => { changes.push(next); currentSort = next; }}
        emptyIcon={<span />}
        emptyTitle="Empty"
        emptyDescription="None"
      />,
    );

    const btn = screen.getByRole('button', { name: 'Restarts' });
    await user.click(btn);
    expect(changes.at(-1)).toEqual({ key: 'restarts', dir: 'asc' });
    expect(toSortParams(changes.at(-1)!)).toEqual({ sort_by: 'restarts', sort_order: 'asc' });

    rerender(
      <K8sDataTable
        columns={[
          { header: 'Name', sortKey: 'name', render: (r) => r.name },
          { header: 'Restarts', sortKey: 'restarts', render: (r) => r.restarts },
        ]}
        items={rows}
        rowKey={(r) => r.id}
        loading={false}
        sort={currentSort}
        onSortChange={(next) => { changes.push(next); currentSort = next; }}
        emptyIcon={<span />}
        emptyTitle="Empty"
        emptyDescription="None"
      />,
    );
    await user.click(btn);
    expect(changes.at(-1)).toEqual({ key: 'restarts', dir: 'desc' });

    // Because manualSort defaults to true for controlled tables, row order remains exactly as provided by server
    const cells = screen.getAllByRole('cell');
    expect(cells[0]).toHaveTextContent('beta');
  });
});
