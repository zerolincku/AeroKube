import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { Loader2, Pencil, Plus, RotateCcw, Search, Trash2 } from 'lucide-react';
import {
  resourceCatalogApi,
  type CreateExtendedResourceInput,
  type ExtendedResourceCategory,
  type ExtendedResourceColorTone,
  type ExtendedResourceDefinition,
  type ExtendedResourceDisplayMode,
  type ExtendedResourceMatchType,
  type ExtendedResourceValueFormat,
} from '@/api/modules/resourceCatalog';
import { normalizeApiError } from '@/api/error';
import {
  categoryLabelKey,
  COLOR_TONE_STYLES,
  EXTENDED_RESOURCE_CATEGORIES,
} from '@/lib/extended-resources';
import { useResourceCatalogStore } from '@/store/useResourceCatalogStore';
import { CategoryIcon } from '@/components/clusters/ExtendedResourceWidgets';
import { ErrorNotice } from '@/components/rbac/shared';
import { cn } from '@/lib/utils';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { EmptyState } from '@/components/ui/empty-state';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { TableSkeleton } from '@/components/ui/table-skeleton';

const MATCH_TYPES: ExtendedResourceMatchType[] = ['exact', 'prefix'];
const VALUE_FORMATS: ExtendedResourceValueFormat[] = ['count', 'bytes', 'mib', 'percent', 'bandwidth', 'raw'];
const DISPLAY_MODES: ExtendedResourceDisplayMode[] = ['slot', 'bar', 'badge'];
const COLOR_TONES: ExtendedResourceColorTone[] = ['violet', 'cyan', 'emerald', 'amber', 'sky', 'rose', 'indigo', 'slate'];

interface FormState {
  resource_key: string;
  match_type: ExtendedResourceMatchType;
  display_name: string;
  display_name_zh: string;
  short_name: string;
  category: ExtendedResourceCategory;
  vendor: string;
  unit: string;
  value_format: ExtendedResourceValueFormat;
  display_mode: ExtendedResourceDisplayMode;
  color_tone: ExtendedResourceColorTone;
  quota_key: string;
  node_label_keys_text: string;
  description: string;
  sort_order: number;
  enabled: boolean;
}

const EMPTY_FORM: FormState = {
  resource_key: '',
  match_type: 'exact',
  display_name: '',
  display_name_zh: '',
  short_name: '',
  category: 'accelerator',
  vendor: '',
  unit: 'Card',
  value_format: 'count',
  display_mode: 'slot',
  color_tone: 'violet',
  quota_key: '',
  node_label_keys_text: '',
  description: '',
  sort_order: 100,
  enabled: true,
};

export function ResourceCatalogPanel() {
  const { t, i18n } = useTranslation();
  const setStoreItems = useResourceCatalogStore((s) => s.setItems);

  const [items, setItems] = useState<ExtendedResourceDefinition[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [categoryFilter, setCategoryFilter] = useState<string>('all');
  const [search, setSearch] = useState('');

  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<ExtendedResourceDefinition | null>(null);
  const [form, setForm] = useState<FormState>(EMPTY_FORM);
  const [saving, setSaving] = useState(false);
  const [togglingId, setTogglingId] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<ExtendedResourceDefinition | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [resetOpen, setResetOpen] = useState(false);
  const [resetting, setResetting] = useState(false);

  const loadCatalog = useCallback(async (showSpinner = true) => {
    if (showSpinner) {
      setLoading(true);
      setError(null);
    }
    try {
      const res = await resourceCatalogApi.list();
      const next = res.items ?? [];
      setItems(next);
      setStoreItems(next);
    } catch (err) {
      setError(normalizeApiError(err).message);
    } finally {
      setLoading(false);
    }
  }, [setStoreItems]);

  useEffect(() => {
    let cancelled = false;
    void resourceCatalogApi
      .list()
      .then((res) => {
        if (cancelled) return;
        const next = res.items ?? [];
        setItems(next);
        setStoreItems(next);
      })
      .catch((err) => {
        if (!cancelled) setError(normalizeApiError(err).message);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => { cancelled = true; };
  }, [setStoreItems]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return items.filter((item) => {
      if (categoryFilter !== 'all' && item.category !== categoryFilter) return false;
      if (!q) return true;
      return (
        item.resource_key.toLowerCase().includes(q)
        || item.display_name.toLowerCase().includes(q)
        || item.display_name_zh.toLowerCase().includes(q)
        || item.short_name.toLowerCase().includes(q)
        || item.vendor.toLowerCase().includes(q)
      );
    });
  }, [items, categoryFilter, search]);

  const categoryCounts = useMemo(() => {
    const counts: Record<string, number> = { all: items.length };
    for (const c of EXTENDED_RESOURCE_CATEGORIES) counts[c] = 0;
    for (const item of items) counts[item.category] = (counts[item.category] ?? 0) + 1;
    return counts;
  }, [items]);

  const openCreate = () => {
    setEditing(null);
    setForm(EMPTY_FORM);
    setDialogOpen(true);
  };

  const openEdit = (d: ExtendedResourceDefinition) => {
    setEditing(d);
    setForm({
      resource_key: d.resource_key,
      match_type: d.match_type,
      display_name: d.display_name,
      display_name_zh: d.display_name_zh,
      short_name: d.short_name,
      category: d.category,
      vendor: d.vendor,
      unit: d.unit,
      value_format: d.value_format,
      display_mode: d.display_mode,
      color_tone: d.color_tone,
      quota_key: d.quota_key,
      node_label_keys_text: (d.node_label_keys ?? []).join(', '),
      description: d.description,
      sort_order: d.sort_order,
      enabled: d.enabled,
    });
    setDialogOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.resource_key.trim() || !form.display_name.trim()) {
      toast.error(t('resourceCatalog.requiredFields', { defaultValue: 'Resource Key and Display Name are required.' }));
      return;
    }
    setSaving(true);
    try {
      const nodeLabels = form.node_label_keys_text
        .split(/[,\n]/)
        .map((s) => s.trim())
        .filter(Boolean);

      if (editing) {
        await resourceCatalogApi.update(editing.id, {
          resource_key: editing.builtin ? undefined : form.resource_key.trim(),
          match_type: editing.builtin ? undefined : form.match_type,
          display_name: form.display_name.trim(),
          display_name_zh: form.display_name_zh.trim(),
          short_name: form.short_name.trim(),
          category: form.category,
          vendor: form.vendor.trim(),
          unit: form.unit.trim(),
          value_format: form.value_format,
          display_mode: form.display_mode,
          color_tone: form.color_tone,
          quota_key: form.quota_key.trim(),
          node_label_keys: nodeLabels,
          description: form.description.trim(),
          sort_order: Number(form.sort_order) || 100,
          enabled: form.enabled,
          version: editing.version,
        });
        toast.success(t('resourceCatalog.updated', { defaultValue: 'Extended resource definition updated' }));
      } else {
        const payload: CreateExtendedResourceInput = {
          resource_key: form.resource_key.trim(),
          match_type: form.match_type,
          display_name: form.display_name.trim(),
          display_name_zh: form.display_name_zh.trim(),
          short_name: form.short_name.trim(),
          category: form.category,
          vendor: form.vendor.trim(),
          unit: form.unit.trim(),
          value_format: form.value_format,
          display_mode: form.display_mode,
          color_tone: form.color_tone,
          quota_key: form.quota_key.trim(),
          node_label_keys: nodeLabels,
          description: form.description.trim(),
          sort_order: Number(form.sort_order) || 100,
          enabled: form.enabled,
        };
        await resourceCatalogApi.create(payload);
        toast.success(t('resourceCatalog.created', { defaultValue: 'Extended resource definition created' }));
      }
      setDialogOpen(false);
      await loadCatalog(false);
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setSaving(false);
    }
  };

  const handleToggleEnabled = async (d: ExtendedResourceDefinition, nextEnabled: boolean) => {
    setTogglingId(d.id);
    try {
      await resourceCatalogApi.update(d.id, { enabled: nextEnabled, version: d.version });
      await loadCatalog(false);
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setTogglingId(null);
    }
  };

  const handleDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await resourceCatalogApi.remove(deleteTarget.id);
      toast.success(t('resourceCatalog.deleted', { defaultValue: 'Extended resource definition deleted' }));
      setDeleteTarget(null);
      await loadCatalog(false);
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setDeleting(false);
    }
  };

  const handleResetBuiltins = async () => {
    setResetting(true);
    try {
      const res = await resourceCatalogApi.resetBuiltins();
      const next = res.items ?? [];
      setItems(next);
      setStoreItems(next);
      setResetOpen(false);
      toast.success(t('resourceCatalog.resetSuccess', { defaultValue: 'Restored {{count}} built-in resource definitions', count: res.restored_count }));
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setResetting(false);
    }
  };

  const isZh = i18n.language.toLowerCase().startsWith('zh');

  return (
    <>
      <Card className="shadow-none">
        <CardHeader className="flex flex-col gap-3 border-b pb-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="text-base">{t('resourceCatalog.title', { defaultValue: 'Extended Resource Catalog' })}</CardTitle>
            <CardDescription className="mt-1">
              {t('resourceCatalog.subtitle', { defaultValue: 'Configure GPU, NPU, RDMA/SR-IOV/ENI network, hugepages, local storage, and custom device plugin rendering & quota mappings.' })}
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="outline" onClick={() => setResetOpen(true)}>
              <RotateCcw className="mr-1.5 h-3.5 w-3.5" />
              {t('resourceCatalog.resetBuiltins', { defaultValue: 'Restore Built-ins' })}
            </Button>
            <Button size="sm" onClick={openCreate}>
              <Plus className="mr-1.5 h-4 w-4" />
              {t('resourceCatalog.add', { defaultValue: 'Add Resource' })}
            </Button>
          </div>
        </CardHeader>

        <div className="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/80 bg-card px-4 py-3">
          <div className="flex flex-wrap items-center gap-1.5">
            {(['all', ...EXTENDED_RESOURCE_CATEGORIES] as const).map((cat) => (
              <Button
                key={cat}
                type="button"
                size="sm"
                variant={categoryFilter === cat ? 'default' : 'outline'}
                className="h-7 gap-1 px-2.5 text-xs"
                onClick={() => setCategoryFilter(cat)}
              >
                {cat !== 'all' && <CategoryIcon category={cat} className="size-3" />}
                <span>{cat === 'all' ? t('resourceCatalog.allCategories', { defaultValue: 'All' }) : t(categoryLabelKey(cat), { defaultValue: cat })}</span>
                <span className="font-mono text-[10px] opacity-75">({categoryCounts[cat] ?? 0})</span>
              </Button>
            ))}
          </div>
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('resourceCatalog.searchPlaceholder', { defaultValue: 'Search key, name, vendor...' })}
              className="h-8 pl-8 text-xs"
            />
          </div>
        </div>

        <CardContent className="p-0">
          {loading ? (
            <div className="p-4"><TableSkeleton rows={5} columns={6} /></div>
          ) : error ? (
            <div className="p-4"><ErrorNotice error={new Error(error)} retry={() => void loadCatalog()} /></div>
          ) : filtered.length === 0 ? (
            <EmptyState
              title={t('resourceCatalog.emptyTitle', { defaultValue: 'No resource definitions found' })}
              description={t('resourceCatalog.emptyDesc', { defaultValue: 'Try adjusting your category filter or add a custom extended resource definition.' })}
            />
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[960px]">
                <TableHeader className="bg-muted/30">
                  <TableRow>
                    <TableHead>{t('resourceCatalog.columns.resourceKey', { defaultValue: 'Resource Key' })}</TableHead>
                    <TableHead>{t('resourceCatalog.columns.display', { defaultValue: 'Display & Preview' })}</TableHead>
                    <TableHead>{t('resourceCatalog.columns.category', { defaultValue: 'Category' })}</TableHead>
                    <TableHead>{t('resourceCatalog.columns.formatMode', { defaultValue: 'Format / Mode' })}</TableHead>
                    <TableHead>{t('resourceCatalog.columns.quotaKey', { defaultValue: 'Quota Key' })}</TableHead>
                    <TableHead>{t('systemSettings.models.columns.status')}</TableHead>
                    <TableHead className="pr-4 text-right">{t('systemSettings.common.actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filtered.map((item) => {
                    const tone = COLOR_TONE_STYLES[item.color_tone] ?? COLOR_TONE_STYLES.slate;
                    return (
                      <TableRow key={item.id} className={!item.enabled ? 'opacity-60' : undefined}>
                        <TableCell>
                          <div className="flex flex-wrap items-center gap-1.5">
                            <code className="font-mono text-xs font-medium">{item.resource_key}</code>
                            <Badge variant="outline" className="h-4 px-1 font-mono text-[9px] uppercase">
                              {item.match_type}
                            </Badge>
                            {item.builtin && (
                              <Badge variant="secondary" className="h-4 px-1 text-[9px]">
                                {t('resourceCatalog.builtinBadge', { defaultValue: 'Built-in' })}
                              </Badge>
                            )}
                          </div>
                          {item.description && (
                            <div className="mt-0.5 max-w-[280px] truncate text-[11px] text-muted-foreground" title={item.description}>
                              {item.description}
                            </div>
                          )}
                        </TableCell>
                        <TableCell>
                          <div className="space-y-1">
                            <div className="text-xs font-medium">
                              {isZh && item.display_name_zh ? item.display_name_zh : item.display_name}
                              {item.vendor && <span className="ml-1.5 font-mono text-[10px] text-muted-foreground">· {item.vendor}</span>}
                            </div>
                            <Badge variant="outline" className={cn('h-5 gap-1 px-1.5 font-mono text-[10px]', tone.badge)}>
                              <CategoryIcon category={item.category} className="size-2.5" />
                              <span>{item.short_name || item.resource_key.split('/').pop()}: 2/4</span>
                            </Badge>
                          </div>
                        </TableCell>
                        <TableCell>
                          <span className="inline-flex items-center gap-1.5 text-xs">
                            <CategoryIcon category={item.category} className="size-3.5 text-muted-foreground" />
                            <span>{t(categoryLabelKey(item.category), { defaultValue: item.category })}</span>
                          </span>
                        </TableCell>
                        <TableCell className="font-mono text-[11px] text-muted-foreground">
                          <div>{item.value_format}{item.unit ? ` (${item.unit})` : ''}</div>
                          <div className="text-[10px] uppercase opacity-80">{item.display_mode} · #{item.sort_order}</div>
                        </TableCell>
                        <TableCell className="max-w-[200px] truncate font-mono text-[11px] text-muted-foreground" title={item.quota_key}>
                          {item.quota_key || '—'}
                        </TableCell>
                        <TableCell>
                          <Switch
                            checked={item.enabled}
                            disabled={togglingId === item.id}
                            onCheckedChange={(checked) => void handleToggleEnabled(item, checked)}
                            aria-label={`Toggle ${item.resource_key}`}
                          />
                        </TableCell>
                        <TableCell className="pr-4 text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button size="sm" variant="ghost" onClick={() => openEdit(item)}>
                              <Pencil className="h-3.5 w-3.5" />
                            </Button>
                            {!item.builtin && (
                              <Button
                                size="sm"
                                variant="ghost"
                                className="text-destructive hover:text-destructive"
                                onClick={() => setDeleteTarget(item)}
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </Button>
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {editing
                ? t('resourceCatalog.editTitle', { defaultValue: 'Edit Extended Resource Definition' })
                : t('resourceCatalog.createTitle', { defaultValue: 'Add Extended Resource Definition' })}
            </DialogTitle>
            <DialogDescription>
              {t('resourceCatalog.dialogDesc', { defaultValue: 'Define how Kubernetes extended resources are categorized, formatted, and mapped to Namespace ResourceQuotas.' })}
            </DialogDescription>
          </DialogHeader>

          <form onSubmit={handleSave} className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="space-y-1.5 sm:col-span-2">
                <Label>{t('resourceCatalog.columns.resourceKey', { defaultValue: 'Resource Key' })}</Label>
                <Input
                  value={form.resource_key}
                  disabled={Boolean(editing?.builtin)}
                  onChange={(e) => setForm((f) => ({ ...f, resource_key: e.target.value }))}
                  placeholder="nvidia.com/gpu or rdma/"
                  className="font-mono text-xs"
                  required
                />
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.matchType', { defaultValue: 'Match Type' })}</Label>
                <Select
                  value={form.match_type}
                  disabled={Boolean(editing?.builtin)}
                  onValueChange={(v) => setForm((f) => ({ ...f, match_type: v as ExtendedResourceMatchType }))}
                >
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {MATCH_TYPES.map((m) => (
                      <SelectItem key={m} value={m}>{m}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-3">
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.displayName', { defaultValue: 'Display Name (EN)' })}</Label>
                <Input value={form.display_name} onChange={(e) => setForm((f) => ({ ...f, display_name: e.target.value }))} placeholder="NVIDIA GPU" required />
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.displayNameZh', { defaultValue: 'Display Name (ZH)' })}</Label>
                <Input value={form.display_name_zh} onChange={(e) => setForm((f) => ({ ...f, display_name_zh: e.target.value }))} placeholder="NVIDIA GPU 显卡" />
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.shortName', { defaultValue: 'Short Badge Name' })}</Label>
                <Input value={form.short_name} onChange={(e) => setForm((f) => ({ ...f, short_name: e.target.value }))} placeholder="NV-GPU" className="font-mono text-xs" />
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-3">
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.columns.category', { defaultValue: 'Category' })}</Label>
                <Select value={form.category} onValueChange={(v) => setForm((f) => ({ ...f, category: v as ExtendedResourceCategory }))}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {EXTENDED_RESOURCE_CATEGORIES.map((c) => (
                      <SelectItem key={c} value={c}>{t(categoryLabelKey(c), { defaultValue: c })}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.vendor', { defaultValue: 'Vendor / Ecosystem' })}</Label>
                <Input value={form.vendor} onChange={(e) => setForm((f) => ({ ...f, vendor: e.target.value }))} placeholder="nvidia / rdma / huawei" className="font-mono text-xs" />
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.unit', { defaultValue: 'Unit' })}</Label>
                <Input value={form.unit} onChange={(e) => setForm((f) => ({ ...f, unit: e.target.value }))} placeholder="Card / Port / MiB / Bytes" className="font-mono text-xs" />
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-4">
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.valueFormat', { defaultValue: 'Value Format' })}</Label>
                <Select value={form.value_format} onValueChange={(v) => setForm((f) => ({ ...f, value_format: v as ExtendedResourceValueFormat }))}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {VALUE_FORMATS.map((vf) => <SelectItem key={vf} value={vf}>{vf}</SelectItem>)}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.displayMode', { defaultValue: 'Display Mode' })}</Label>
                <Select value={form.display_mode} onValueChange={(v) => setForm((f) => ({ ...f, display_mode: v as ExtendedResourceDisplayMode }))}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {DISPLAY_MODES.map((dm) => <SelectItem key={dm} value={dm}>{dm}</SelectItem>)}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.colorTone', { defaultValue: 'Color Tone' })}</Label>
                <Select value={form.color_tone} onValueChange={(v) => setForm((f) => ({ ...f, color_tone: v as ExtendedResourceColorTone }))}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {COLOR_TONES.map((ct) => <SelectItem key={ct} value={ct}>{ct}</SelectItem>)}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.sortOrder', { defaultValue: 'Sort Order' })}</Label>
                <Input type="number" min={0} max={99999} value={form.sort_order} onChange={(e) => setForm((f) => ({ ...f, sort_order: Number(e.target.value) }))} className="font-mono text-xs" />
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.columns.quotaKey', { defaultValue: 'Quota Key' })}</Label>
                <Input value={form.quota_key} onChange={(e) => setForm((f) => ({ ...f, quota_key: e.target.value }))} placeholder="requests.nvidia.com/gpu" className="font-mono text-xs" />
              </div>
              <div className="space-y-1.5">
                <Label>{t('resourceCatalog.fields.nodeLabelKeys', { defaultValue: 'Hardware Model Node Labels' })}</Label>
                <Input value={form.node_label_keys_text} onChange={(e) => setForm((f) => ({ ...f, node_label_keys_text: e.target.value }))} placeholder="nvidia.com/gpu.product, accelerator" className="font-mono text-xs" />
              </div>
            </div>

            <div className="space-y-1.5">
              <Label>{t('resourceCatalog.fields.description', { defaultValue: 'Description' })}</Label>
              <Input value={form.description} onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))} placeholder="Brief description of the extended resource" />
            </div>

            <div className="flex items-center justify-between rounded-md border px-3 py-2.5">
              <Label className="cursor-pointer">{t('systemSettings.common.enabled')}</Label>
              <Switch checked={form.enabled} onCheckedChange={(checked) => setForm((f) => ({ ...f, enabled: checked }))} />
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDialogOpen(false)}>{t('systemSettings.common.cancel')}</Button>
              <Button type="submit" disabled={saving}>
                {saving && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
                {t('systemSettings.common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={Boolean(deleteTarget)} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('resourceCatalog.deleteTitle', { defaultValue: 'Delete Extended Resource Definition' })}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('resourceCatalog.deleteDesc', { defaultValue: 'Are you sure you want to delete "{{key}}"? Existing Kubernetes resources will fall back to generic rendering.', key: deleteTarget?.resource_key ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('systemSettings.common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleDelete()} disabled={deleting}>{t('systemSettings.common.delete')}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={resetOpen} onOpenChange={setResetOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('resourceCatalog.resetTitle', { defaultValue: 'Restore Built-in Definitions' })}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('resourceCatalog.resetDesc', { defaultValue: 'This will restore all built-in GPU, NPU, RDMA, network, hugepages, and storage definitions to their defaults while preserving your custom entries.' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('systemSettings.common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleResetBuiltins()} disabled={resetting}>
              {resetting && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
              {t('resourceCatalog.resetConfirm', { defaultValue: 'Restore Defaults' })}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
