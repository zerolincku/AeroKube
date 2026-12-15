import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { Bot, CheckCircle2, Layers, Loader2, Pencil, PlugZap, Plus, RefreshCw, ShieldCheck, Star, Trash2 } from 'lucide-react';
import { aiApi, type AIExecutionMode, type AIModelConfig, type AIModelConfigInput, type AIPolicyConfig } from '@/api/modules/ai';
import { can } from '@/api/modules/rbac';
import { useStore } from '@/store/useStore';
import { ResourceCatalogPanel } from './ResourceCatalogPanel';
import { normalizeApiError } from '@/api/error';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { EmptyState } from '@/components/ui/empty-state';
import { TableSkeleton } from '@/components/ui/table-skeleton';

const EMPTY_MODEL: AIModelConfigInput = {
  name: '', base_url: 'https://api.openai.com/v1', model_name: 'gpt-4o-mini',
  api_key: '', temperature: 0.2, context_window: 0, max_output_tokens: 0, is_default: true, enabled: true,
};

const DEFAULT_POLICY: AIPolicyConfig = {
  id: 'default', default_mode: 'approval', max_allowed_mode: 'full', prod_max_mode: 'approval',
  require_approval_for_destructive: true, max_steps_per_run: 0, max_writes_per_run: 5, approval_ttl_seconds: 900,
};

const AI_MODES: AIExecutionMode[] = ['read_only', 'approval', 'full'];

export default function SystemSettingsPage() {
  const { t } = useTranslation();
  const identity = useStore((s) => s.identity);
  const canConfigAI = can(identity, 'ai.config.write');
  const canConfigResources = can(identity, 'settings.resources.write');
  const defaultTab = canConfigAI ? 'models' : 'resources';
  const [models, setModels] = useState<AIModelConfig[]>([]);
  const [modelsLoading, setModelsLoading] = useState(canConfigAI);
  const [modelsError, setModelsError] = useState<string | null>(null);
  const [policy, setPolicy] = useState<AIPolicyConfig>(DEFAULT_POLICY);
  const [policySaving, setPolicySaving] = useState(false);

  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingModel, setEditingModel] = useState<AIModelConfig | null>(null);
  const [form, setForm] = useState<AIModelConfigInput>(EMPTY_MODEL);
  const [savingModel, setSavingModel] = useState(false);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<AIModelConfig | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadAll = useCallback(async (showSpinner = true) => {
    if (!canConfigAI) { setModelsLoading(false); return; }
    if (showSpinner) { setModelsLoading(true); setModelsError(null); }
    try {
      const [modelsRes, policyRes] = await Promise.all([aiApi.listModels(), aiApi.getPolicy()]);
      setModels(modelsRes.items ?? []);
      setPolicy(policyRes);
    } catch (err) {
      setModelsError(normalizeApiError(err).message);
    } finally {
      setModelsLoading(false);
    }
  }, [canConfigAI]);

  useEffect(() => {
    if (!canConfigAI) return;
    let cancelled = false;
    void Promise.all([aiApi.listModels(), aiApi.getPolicy()])
      .then(([m, p]) => { if (!cancelled) { setModels(m.items ?? []); setPolicy(p); } })
      .catch((err) => { if (!cancelled) setModelsError(normalizeApiError(err).message); })
      .finally(() => { if (!cancelled) setModelsLoading(false); });
    return () => { cancelled = true; };
  }, [canConfigAI]);

  const openCreate = () => {
    setEditingModel(null);
    setForm({ ...EMPTY_MODEL, is_default: models.length === 0 });
    setDialogOpen(true);
  };

  const openEdit = (m: AIModelConfig) => {
    setEditingModel(m);
    setForm({
      name: m.name, base_url: m.base_url, model_name: m.model_name, api_key: '',
      temperature: m.temperature, context_window: m.context_window || 131072,
      max_output_tokens: m.max_output_tokens || 0, is_default: m.is_default, enabled: m.enabled,
    });
    setDialogOpen(true);
  };

  const handleSaveModel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.name.trim() || !form.base_url.trim() || !form.model_name.trim()) return void toast.error(t('systemSettings.models.requiredFields'));
    if (!editingModel && !form.api_key?.trim()) return void toast.error(t('systemSettings.models.apiKeyRequired'));
    setSavingModel(true);
    try {
      const basePayload = {
        name: form.name.trim(), base_url: form.base_url.trim(), model_name: form.model_name.trim(),
        temperature: Number(form.temperature),
        context_window: Number(form.context_window) > 0 ? Number(form.context_window) : 131072,
        max_output_tokens: Number(form.max_output_tokens) > 0 ? Number(form.max_output_tokens) : 0,
        is_default: form.is_default, enabled: form.enabled,
      };
      if (editingModel) {
        const payload: Partial<AIModelConfigInput> = { ...basePayload };
        if (form.api_key?.trim()) payload.api_key = form.api_key.trim();
        await aiApi.updateModel(editingModel.id, payload);
        toast.success(t('systemSettings.models.updated'));
      } else {
        await aiApi.createModel({ ...form, ...basePayload, api_key: form.api_key?.trim() });
        toast.success(t('systemSettings.models.created'));
      }
      setDialogOpen(false);
      await loadAll();
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setSavingModel(false);
    }
  };

  const handleTestModel = async (m: AIModelConfig) => {
    setTestingId(m.id);
    try {
      const res = await aiApi.testModel(m.id);
      if (res.ok) toast.success(t('systemSettings.models.testSuccess', { latency: res.latency_ms }));
      else toast.error(res.message || t('systemSettings.models.testFailed'));
    } catch (err) { toast.error(normalizeApiError(err).message); } finally { setTestingId(null); }
  };

  const handleSetDefault = async (m: AIModelConfig) => {
    try {
      await aiApi.updateModel(m.id, { is_default: true, enabled: true });
      toast.success(t('systemSettings.models.setDefaultSuccess'));
      await loadAll();
    } catch (err) { toast.error(normalizeApiError(err).message); }
  };

  const handleDeleteModel = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await aiApi.deleteModel(deleteTarget.id);
      toast.success(t('systemSettings.models.deleted'));
      setDeleteTarget(null);
      await loadAll();
    } catch (err) { toast.error(normalizeApiError(err).message); } finally { setDeleting(false); }
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    setPolicySaving(true);
    try {
      setPolicy(await aiApi.updatePolicy({
        default_mode: policy.default_mode, max_allowed_mode: policy.max_allowed_mode, prod_max_mode: policy.prod_max_mode,
        require_approval_for_destructive: policy.require_approval_for_destructive,
        max_steps_per_run: Number(policy.max_steps_per_run), max_writes_per_run: Number(policy.max_writes_per_run),
        approval_ttl_seconds: Number(policy.approval_ttl_seconds),
      }));
      toast.success(t('systemSettings.policy.saved'));
    } catch (err) { toast.error(normalizeApiError(err).message); } finally { setPolicySaving(false); }
  };

  const policyModeFields = [
    { key: 'default_mode' as const, label: t('systemSettings.policy.defaultMode') },
    { key: 'max_allowed_mode' as const, label: t('systemSettings.policy.maxAllowedMode') },
    { key: 'prod_max_mode' as const, label: t('systemSettings.policy.prodMaxMode') },
  ];

  const policyLimitFields = [
    { key: 'max_steps_per_run' as const, label: t('systemSettings.policy.maxSteps'), max: 200, placeholder: t('systemSettings.policy.maxStepsPlaceholder') },
    { key: 'max_writes_per_run' as const, label: t('systemSettings.policy.maxWrites'), max: 100, placeholder: '5' },
    { key: 'approval_ttl_seconds' as const, label: t('systemSettings.policy.approvalTtl'), max: 86400, placeholder: t('systemSettings.policy.approvalTtlPlaceholder') },
  ];

  return (
    <div className="space-y-5">
      <PageHeader title={t('systemSettings.title')} description={t('systemSettings.description')}>
        <Button variant="outline" size="sm" onClick={() => void loadAll()} disabled={modelsLoading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${modelsLoading ? 'animate-spin' : ''}`} />
          {t('rbac.refresh')}
        </Button>
      </PageHeader>

      <Tabs defaultValue={defaultTab} className="space-y-4">
        <TabsList>
          {canConfigAI && <TabsTrigger value="models" className="gap-1.5"><Bot className="h-4 w-4" />{t('systemSettings.tabs.models')}</TabsTrigger>}
          {canConfigAI && <TabsTrigger value="policy" className="gap-1.5"><ShieldCheck className="h-4 w-4" />{t('systemSettings.tabs.policy')}</TabsTrigger>}
          {canConfigResources && <TabsTrigger value="resources" className="gap-1.5"><Layers className="h-4 w-4" />{t('systemSettings.tabs.resources', { defaultValue: 'Extended Resources' })}</TabsTrigger>}
        </TabsList>

        <TabsContent value="models" className="space-y-4">
          <Card className="shadow-none">
            <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-4">
              <div>
                <CardTitle className="text-base">{t('systemSettings.models.title')}</CardTitle>
                <CardDescription className="mt-1">{t('systemSettings.models.subtitle')}</CardDescription>
              </div>
              <Button size="sm" onClick={openCreate}><Plus className="mr-1.5 h-4 w-4" />{t('systemSettings.models.add')}</Button>
            </CardHeader>
            <CardContent className="p-0">
              {modelsLoading ? (
                <div className="p-4"><TableSkeleton rows={3} columns={5} /></div>
              ) : modelsError ? (
                <div className="p-4"><ErrorNotice error={new Error(modelsError)} retry={() => void loadAll()} /></div>
              ) : models.length === 0 ? (
                <EmptyState title={t('systemSettings.models.emptyTitle')} description={t('systemSettings.models.emptyDesc')} />
              ) : (
                <div className="overflow-x-auto">
                  <Table className="min-w-[820px]">
                    <TableHeader className="bg-muted/30">
                      <TableRow>
                        <TableHead>{t('systemSettings.models.columns.name')}</TableHead>
                        <TableHead>{t('systemSettings.models.columns.model')}</TableHead>
                        <TableHead>{t('systemSettings.models.columns.baseUrl')}</TableHead>
                        <TableHead>{t('systemSettings.models.columns.status')}</TableHead>
                        <TableHead className="pr-4 text-right">{t('systemSettings.common.actions')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {models.map((m) => (
                        <TableRow key={m.id}>
                          <TableCell className="font-medium">
                            <div className="flex items-center gap-2">
                              <span>{m.name}</span>
                              {m.is_default && (
                                <Badge variant="secondary" className="gap-1 text-[11px]">
                                  <Star className="h-3 w-3 fill-current" />{t('systemSettings.models.default')}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="font-mono text-xs">{m.model_name}</TableCell>
                          <TableCell className="max-w-64 truncate font-mono text-xs text-muted-foreground">{m.base_url}</TableCell>
                          <TableCell>
                            <Badge variant={m.enabled ? 'default' : 'outline'}>
                              {m.enabled ? t('systemSettings.common.enabled') : t('systemSettings.common.disabled')}
                            </Badge>
                          </TableCell>
                          <TableCell className="pr-4 text-right">
                            <div className="inline-flex items-center justify-end gap-1">
                              <Button size="sm" variant="ghost" disabled={testingId === m.id} onClick={() => void handleTestModel(m)}>
                                {testingId === m.id ? <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" /> : <PlugZap className="mr-1 h-3.5 w-3.5" />}
                                {t('systemSettings.models.test')}
                              </Button>
                              {!m.is_default && (
                                <Button size="sm" variant="ghost" onClick={() => void handleSetDefault(m)}>
                                  <CheckCircle2 className="mr-1 h-3.5 w-3.5" />{t('systemSettings.models.setDefault')}
                                </Button>
                              )}
                              <Button size="sm" variant="ghost" onClick={() => openEdit(m)}><Pencil className="h-3.5 w-3.5" /></Button>
                              <Button size="sm" variant="ghost" className="text-destructive hover:text-destructive" onClick={() => setDeleteTarget(m)}><Trash2 className="h-3.5 w-3.5" /></Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="policy">
          <Card className="shadow-none">
            <CardHeader className="border-b pb-4">
              <CardTitle className="text-base">{t('systemSettings.policy.title')}</CardTitle>
              <CardDescription>{t('systemSettings.policy.subtitle')}</CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              <form onSubmit={handleSavePolicy} className="w-full divide-y">
                <div className="grid gap-5 p-6 sm:grid-cols-3">
                  {policyModeFields.map(({ key, label }) => (
                    <div key={key} className="space-y-2">
                      <Label>{label}</Label>
                      <Select value={policy[key]} onValueChange={(v) => setPolicy((p) => ({ ...p, [key]: v as AIExecutionMode }))}>
                        <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                        <SelectContent>
                          {AI_MODES.map((mode) => <SelectItem key={mode} value={mode}>{t(`ai.modes.${mode}`)}</SelectItem>)}
                        </SelectContent>
                      </Select>
                    </div>
                  ))}
                </div>

                <div className="flex items-center justify-between gap-6 p-6">
                  <div className="space-y-1">
                    <Label className="text-sm font-medium">{t('systemSettings.policy.requireDestructiveApproval')}</Label>
                    <p className="text-xs text-muted-foreground">{t('systemSettings.policy.requireDestructiveApprovalHint')}</p>
                  </div>
                  <Switch checked={policy.require_approval_for_destructive} onCheckedChange={(checked) => setPolicy((p) => ({ ...p, require_approval_for_destructive: checked }))} />
                </div>

                <div className="grid items-end gap-5 p-6 sm:grid-cols-3">
                  {policyLimitFields.map(({ key, label, max, placeholder }) => (
                    <div key={key} className="space-y-2">
                      <Label>{label}</Label>
                      <Input type="number" min={0} max={max} placeholder={placeholder} value={policy[key]} onChange={(e) => setPolicy((p) => ({ ...p, [key]: Number(e.target.value) }))} />
                    </div>
                  ))}
                </div>

                <div className="flex justify-end bg-muted/20 px-6 py-3.5">
                  <Button type="submit" disabled={policySaving}>
                    {policySaving && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
                    {t('systemSettings.common.save')}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>
        </TabsContent>

        {canConfigResources && (
          <TabsContent value="resources" className="space-y-4">
            <ResourceCatalogPanel />
          </TabsContent>
        )}
      </Tabs>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{editingModel ? t('systemSettings.models.editTitle') : t('systemSettings.models.createTitle')}</DialogTitle>
            <DialogDescription>{t('systemSettings.models.dialogDesc')}</DialogDescription>
          </DialogHeader>
          <form onSubmit={handleSaveModel} className="space-y-4">
            <div className="space-y-2">
              <Label>{t('systemSettings.models.columns.name')}</Label>
              <Input value={form.name} onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))} placeholder="DeepSeek-V3 / OpenAI GPT-4o" required />
            </div>
            <div className="space-y-2">
              <Label>{t('systemSettings.models.columns.baseUrl')}</Label>
              <Input value={form.base_url} onChange={(e) => setForm((f) => ({ ...f, base_url: e.target.value }))} placeholder="https://api.openai.com/v1" required />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-2">
                <Label>{t('systemSettings.models.columns.model')}</Label>
                <Input value={form.model_name} onChange={(e) => setForm((f) => ({ ...f, model_name: e.target.value }))} placeholder="gpt-4o-mini" required />
              </div>
              <div className="space-y-2">
                <Label>API Key</Label>
                <Input type="password" value={form.api_key ?? ''} onChange={(e) => setForm((f) => ({ ...f, api_key: e.target.value }))} placeholder={editingModel ? t('systemSettings.models.apiKeyKeepHint') : 'sk-...'} required={!editingModel} />
              </div>
            </div>
            <div className="grid items-end gap-4 sm:grid-cols-3">
              <div className="space-y-2">
                <Label className="block truncate">Temperature</Label>
                <Input type="number" step="0.1" min={0} max={2} placeholder="0.2" value={form.temperature} onChange={(e) => setForm((f) => ({ ...f, temperature: Number(e.target.value) }))} />
              </div>
              <div className="space-y-2">
                <Label className="block truncate">{t('systemSettings.models.contextWindow')}</Label>
                <Input type="number" min={0} max={2000000} placeholder={t('systemSettings.models.contextWindowPlaceholder')} value={form.context_window || ''} onChange={(e) => setForm((f) => ({ ...f, context_window: e.target.value === '' ? 0 : Number(e.target.value) }))} />
              </div>
              <div className="space-y-2">
                <Label className="block truncate">{t('systemSettings.models.maxOutputTokens')}</Label>
                <Input type="number" min={0} max={256000} placeholder={t('systemSettings.models.optionalUnlimited')} value={form.max_output_tokens || ''} onChange={(e) => setForm((f) => ({ ...f, max_output_tokens: e.target.value === '' ? 0 : Number(e.target.value) }))} />
              </div>
            </div>
            {([
              ['is_default', t('systemSettings.models.setDefault')],
              ['enabled', t('systemSettings.common.enabled')],
            ] as const).map(([key, label]) => (
              <div key={key} className="flex items-center justify-between rounded-md border px-3 py-2.5">
                <Label className="cursor-pointer">{label}</Label>
                <Switch checked={Boolean(form[key])} onCheckedChange={(checked) => setForm((f) => ({ ...f, [key]: checked }))} />
              </div>
            ))}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDialogOpen(false)}>{t('systemSettings.common.cancel')}</Button>
              <Button type="submit" disabled={savingModel}>
                {savingModel && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
                {t('systemSettings.common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={Boolean(deleteTarget)} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('systemSettings.models.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('systemSettings.models.deleteDesc', { name: deleteTarget?.name ?? '' })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('systemSettings.common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleDeleteModel()} disabled={deleting}>{t('systemSettings.common.delete')}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
