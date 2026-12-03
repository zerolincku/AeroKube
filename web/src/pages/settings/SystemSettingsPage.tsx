import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import {
  Bot,
  CheckCircle2,
  Loader2,
  Pencil,
  PlugZap,
  Plus,
  RefreshCw,
  ShieldCheck,
  Star,
  Trash2,
} from 'lucide-react';
import {
  aiApi,
  type AIExecutionMode,
  type AIModelConfig,
  type AIModelConfigInput,
  type AIPolicyConfig,
} from '@/api/modules/ai';
import { normalizeApiError } from '@/api/error';
import { PageHeader, ErrorNotice } from '@/components/rbac/shared';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { EmptyState } from '@/components/ui/empty-state';
import { TableSkeleton } from '@/components/ui/table-skeleton';

const emptyModelForm: AIModelConfigInput = {
  name: '',
  base_url: 'https://api.openai.com/v1',
  model_name: 'gpt-4o-mini',
  api_key: '',
  temperature: 0.2,
  context_window: 0,
  max_output_tokens: 0,
  is_default: true,
  enabled: true,
};

const defaultPolicy: AIPolicyConfig = {
  id: 'default',
  default_mode: 'approval',
  max_allowed_mode: 'full',
  prod_max_mode: 'approval',
  require_approval_for_destructive: true,
  max_steps_per_run: 0,
  max_writes_per_run: 5,
  approval_ttl_seconds: 900,
};

export default function SystemSettingsPage() {
  const { t } = useTranslation();

  const [models, setModels] = useState<AIModelConfig[]>([]);
  const [modelsLoading, setModelsLoading] = useState(true);
  const [modelsError, setModelsError] = useState<string | null>(null);

  const [policy, setPolicy] = useState<AIPolicyConfig>(defaultPolicy);
  const [policySaving, setPolicySaving] = useState(false);

  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingModel, setEditingModel] = useState<AIModelConfig | null>(null);
  const [form, setForm] = useState<AIModelConfigInput>(emptyModelForm);
  const [savingModel, setSavingModel] = useState(false);

  const [testingId, setTestingId] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<AIModelConfig | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadAll = useCallback(async () => {
    setModelsLoading(true);
    setModelsError(null);
    try {
      const [modelsRes, policyRes] = await Promise.all([aiApi.listModels(), aiApi.getPolicy()]);
      setModels(modelsRes.items ?? []);
      setPolicy(policyRes);
    } catch (err) {
      setModelsError(normalizeApiError(err).message);
    } finally {
      setModelsLoading(false);
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    const init = async () => {
      try {
        const [modelsRes, policyRes] = await Promise.all([aiApi.listModels(), aiApi.getPolicy()]);
        if (cancelled) return;
        setModels(modelsRes.items ?? []);
        setPolicy(policyRes);
      } catch (err) {
        if (!cancelled) setModelsError(normalizeApiError(err).message);
      } finally {
        if (!cancelled) setModelsLoading(false);
      }
    };
    void init();
    return () => {
      cancelled = true;
    };
  }, []);

  const openCreate = () => {
    setEditingModel(null);
    setForm({
      ...emptyModelForm,
      is_default: models.length === 0,
    });
    setDialogOpen(true);
  };

  const openEdit = (m: AIModelConfig) => {
    setEditingModel(m);
    setForm({
      name: m.name,
      base_url: m.base_url,
      model_name: m.model_name,
      api_key: '',
      temperature: m.temperature,
      context_window: m.context_window || 131072,
      max_output_tokens: m.max_output_tokens || 0,
      is_default: m.is_default,
      enabled: m.enabled,
    });
    setDialogOpen(true);
  };

  const handleSaveModel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.name.trim() || !form.base_url.trim() || !form.model_name.trim()) {
      toast.error(t('systemSettings.models.requiredFields'));
      return;
    }
    if (!editingModel && !form.api_key?.trim()) {
      toast.error(t('systemSettings.models.apiKeyRequired'));
      return;
    }
    setSavingModel(true);
    try {
      const contextWindow = Number(form.context_window) > 0 ? Number(form.context_window) : 131072;
      const maxOutputTokens = Number(form.max_output_tokens) > 0 ? Number(form.max_output_tokens) : 0;
      if (editingModel) {
        const payload: Partial<AIModelConfigInput> = {
          name: form.name.trim(),
          base_url: form.base_url.trim(),
          model_name: form.model_name.trim(),
          temperature: Number(form.temperature),
          context_window: contextWindow,
          max_output_tokens: maxOutputTokens,
          is_default: form.is_default,
          enabled: form.enabled,
        };
        if (form.api_key?.trim()) {
          payload.api_key = form.api_key.trim();
        }
        await aiApi.updateModel(editingModel.id, payload);
        toast.success(t('systemSettings.models.updated'));
      } else {
        await aiApi.createModel({
          ...form,
          name: form.name.trim(),
          base_url: form.base_url.trim(),
          model_name: form.model_name.trim(),
          api_key: form.api_key?.trim(),
          temperature: Number(form.temperature),
          context_window: contextWindow,
          max_output_tokens: maxOutputTokens,
        });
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
      if (res.ok) {
        toast.success(t('systemSettings.models.testSuccess', { latency: res.latency_ms }));
      } else {
        toast.error(res.message || t('systemSettings.models.testFailed'));
      }
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setTestingId(null);
    }
  };

  const handleSetDefault = async (m: AIModelConfig) => {
    try {
      await aiApi.updateModel(m.id, { is_default: true, enabled: true });
      toast.success(t('systemSettings.models.setDefaultSuccess'));
      await loadAll();
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    }
  };

  const handleDeleteModel = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await aiApi.deleteModel(deleteTarget.id);
      toast.success(t('systemSettings.models.deleted'));
      setDeleteTarget(null);
      await loadAll();
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setDeleting(false);
    }
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    setPolicySaving(true);
    try {
      const updated = await aiApi.updatePolicy({
        default_mode: policy.default_mode,
        max_allowed_mode: policy.max_allowed_mode,
        prod_max_mode: policy.prod_max_mode,
        require_approval_for_destructive: policy.require_approval_for_destructive,
        max_steps_per_run: Number(policy.max_steps_per_run),
        max_writes_per_run: Number(policy.max_writes_per_run),
        approval_ttl_seconds: Number(policy.approval_ttl_seconds),
      });
      setPolicy(updated);
      toast.success(t('systemSettings.policy.saved'));
    } catch (err) {
      toast.error(normalizeApiError(err).message);
    } finally {
      setPolicySaving(false);
    }
  };

  return (
    <div className="space-y-5">
      <PageHeader
        title={t('systemSettings.title')}
        description={t('systemSettings.description')}
      >
        <Button variant="outline" size="sm" onClick={() => void loadAll()} disabled={modelsLoading}>
          <RefreshCw className={`mr-1.5 h-4 w-4 ${modelsLoading ? 'animate-spin' : ''}`} />
          {t('rbac.refresh')}
        </Button>
      </PageHeader>

      <Tabs defaultValue="models" className="space-y-4">
        <TabsList>
          <TabsTrigger value="models" className="gap-1.5">
            <Bot className="h-4 w-4" />
            {t('systemSettings.tabs.models')}
          </TabsTrigger>
          <TabsTrigger value="policy" className="gap-1.5">
            <ShieldCheck className="h-4 w-4" />
            {t('systemSettings.tabs.policy')}
          </TabsTrigger>
        </TabsList>

        <TabsContent value="models" className="space-y-4">
          <Card className="shadow-none">
            <CardHeader className="flex flex-row items-center justify-between space-y-0 border-b pb-4">
              <div>
                <CardTitle className="text-base">{t('systemSettings.models.title')}</CardTitle>
                <CardDescription className="mt-1">
                  {t('systemSettings.models.subtitle')}
                </CardDescription>
              </div>
              <Button size="sm" onClick={openCreate}>
                <Plus className="mr-1.5 h-4 w-4" />
                {t('systemSettings.models.add')}
              </Button>
            </CardHeader>
            <CardContent className="p-0">
              {modelsLoading ? (
                <div className="p-4">
                  <TableSkeleton rows={3} columns={5} />
                </div>
              ) : modelsError ? (
                <div className="p-4">
                  <ErrorNotice error={new Error(modelsError)} retry={() => void loadAll()} />
                </div>
              ) : models.length === 0 ? (
                <EmptyState
                  title={t('systemSettings.models.emptyTitle')}
                  description={t('systemSettings.models.emptyDesc')}
                />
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
                                  <Star className="h-3 w-3 fill-current" />
                                  {t('systemSettings.models.default')}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="font-mono text-xs">{m.model_name}</TableCell>
                          <TableCell className="max-w-64 truncate font-mono text-xs text-muted-foreground">
                            {m.base_url}
                          </TableCell>
                          <TableCell>
                            <Badge variant={m.enabled ? 'default' : 'outline'}>
                              {m.enabled ? t('systemSettings.common.enabled') : t('systemSettings.common.disabled')}
                            </Badge>
                          </TableCell>
                          <TableCell className="pr-4 text-right">
                            <div className="inline-flex items-center justify-end gap-1">
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={testingId === m.id}
                                onClick={() => void handleTestModel(m)}
                              >
                                {testingId === m.id ? (
                                  <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                                ) : (
                                  <PlugZap className="mr-1 h-3.5 w-3.5" />
                                )}
                                {t('systemSettings.models.test')}
                              </Button>
                              {!m.is_default && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  onClick={() => void handleSetDefault(m)}
                                >
                                  <CheckCircle2 className="mr-1 h-3.5 w-3.5" />
                                  {t('systemSettings.models.setDefault')}
                                </Button>
                              )}
                              <Button size="sm" variant="ghost" onClick={() => openEdit(m)}>
                                <Pencil className="h-3.5 w-3.5" />
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                className="text-destructive hover:text-destructive"
                                onClick={() => setDeleteTarget(m)}
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </Button>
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
                  <div className="space-y-2">
                    <Label>{t('systemSettings.policy.defaultMode')}</Label>
                    <Select
                      value={policy.default_mode}
                      onValueChange={(v) => setPolicy((p) => ({ ...p, default_mode: v as AIExecutionMode }))}
                    >
                      <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        <SelectItem value="read_only">{t('ai.modes.read_only')}</SelectItem>
                        <SelectItem value="approval">{t('ai.modes.approval')}</SelectItem>
                        <SelectItem value="full">{t('ai.modes.full')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-2">
                    <Label>{t('systemSettings.policy.maxAllowedMode')}</Label>
                    <Select
                      value={policy.max_allowed_mode}
                      onValueChange={(v) => setPolicy((p) => ({ ...p, max_allowed_mode: v as AIExecutionMode }))}
                    >
                      <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        <SelectItem value="read_only">{t('ai.modes.read_only')}</SelectItem>
                        <SelectItem value="approval">{t('ai.modes.approval')}</SelectItem>
                        <SelectItem value="full">{t('ai.modes.full')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-2">
                    <Label>{t('systemSettings.policy.prodMaxMode')}</Label>
                    <Select
                      value={policy.prod_max_mode}
                      onValueChange={(v) => setPolicy((p) => ({ ...p, prod_max_mode: v as AIExecutionMode }))}
                    >
                      <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        <SelectItem value="read_only">{t('ai.modes.read_only')}</SelectItem>
                        <SelectItem value="approval">{t('ai.modes.approval')}</SelectItem>
                        <SelectItem value="full">{t('ai.modes.full')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </div>

                <div className="flex items-center justify-between gap-6 p-6">
                  <div className="space-y-1">
                    <Label className="text-sm font-medium">{t('systemSettings.policy.requireDestructiveApproval')}</Label>
                    <p className="text-xs text-muted-foreground">
                      {t('systemSettings.policy.requireDestructiveApprovalHint')}
                    </p>
                  </div>
                  <Switch
                    checked={policy.require_approval_for_destructive}
                    onCheckedChange={(checked) =>
                      setPolicy((p) => ({ ...p, require_approval_for_destructive: checked }))
                    }
                  />
                </div>

                <div className="grid items-end gap-5 p-6 sm:grid-cols-3">
                  <div className="space-y-2">
                    <Label>{t('systemSettings.policy.maxSteps')}</Label>
                    <Input
                      type="number"
                      min={0}
                      max={200}
                      placeholder={t('systemSettings.policy.maxStepsPlaceholder')}
                      value={policy.max_steps_per_run}
                      onChange={(e) => setPolicy((p) => ({ ...p, max_steps_per_run: Number(e.target.value) }))}
                    />
                  </div>
                  <div className="space-y-2">
                    <Label>{t('systemSettings.policy.maxWrites')}</Label>
                    <Input
                      type="number"
                      min={0}
                      max={100}
                      placeholder="5"
                      value={policy.max_writes_per_run}
                      onChange={(e) => setPolicy((p) => ({ ...p, max_writes_per_run: Number(e.target.value) }))}
                    />
                  </div>
                  <div className="space-y-2">
                    <Label>{t('systemSettings.policy.approvalTtl')}</Label>
                    <Input
                      type="number"
                      min={0}
                      max={86400}
                      placeholder={t('systemSettings.policy.approvalTtlPlaceholder')}
                      value={policy.approval_ttl_seconds}
                      onChange={(e) => setPolicy((p) => ({ ...p, approval_ttl_seconds: Number(e.target.value) }))}
                    />
                  </div>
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
      </Tabs>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {editingModel ? t('systemSettings.models.editTitle') : t('systemSettings.models.createTitle')}
            </DialogTitle>
            <DialogDescription>{t('systemSettings.models.dialogDesc')}</DialogDescription>
          </DialogHeader>
          <form onSubmit={handleSaveModel} className="space-y-4">
            <div className="space-y-2">
              <Label>{t('systemSettings.models.columns.name')}</Label>
              <Input
                value={form.name}
                onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
                placeholder="DeepSeek-V3 / OpenAI GPT-4o"
                required
              />
            </div>
            <div className="space-y-2">
              <Label>{t('systemSettings.models.columns.baseUrl')}</Label>
              <Input
                value={form.base_url}
                onChange={(e) => setForm((f) => ({ ...f, base_url: e.target.value }))}
                placeholder="https://api.openai.com/v1"
                required
              />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-2">
                <Label>{t('systemSettings.models.columns.model')}</Label>
                <Input
                  value={form.model_name}
                  onChange={(e) => setForm((f) => ({ ...f, model_name: e.target.value }))}
                  placeholder="gpt-4o-mini"
                  required
                />
              </div>
              <div className="space-y-2">
                <Label>API Key</Label>
                <Input
                  type="password"
                  value={form.api_key ?? ''}
                  onChange={(e) => setForm((f) => ({ ...f, api_key: e.target.value }))}
                  placeholder={editingModel ? t('systemSettings.models.apiKeyKeepHint') : 'sk-...'}
                  required={!editingModel}
                />
              </div>
            </div>
            <div className="grid items-end gap-4 sm:grid-cols-3">
              <div className="space-y-2">
                <Label className="block truncate">Temperature</Label>
                <Input
                  type="number"
                  step="0.1"
                  min={0}
                  max={2}
                  placeholder="0.2"
                  value={form.temperature}
                  onChange={(e) => setForm((f) => ({ ...f, temperature: Number(e.target.value) }))}
                />
              </div>
              <div className="space-y-2">
                <Label className="block truncate">{t('systemSettings.models.contextWindow')}</Label>
                <Input
                  type="number"
                  min={0}
                  max={2000000}
                  placeholder={t('systemSettings.models.contextWindowPlaceholder')}
                  value={form.context_window || ''}
                  onChange={(e) =>
                    setForm((f) => ({
                      ...f,
                      context_window: e.target.value === '' ? 0 : Number(e.target.value),
                    }))
                  }
                />
              </div>
              <div className="space-y-2">
                <Label className="block truncate">{t('systemSettings.models.maxOutputTokens')}</Label>
                <Input
                  type="number"
                  min={0}
                  max={256000}
                  placeholder={t('systemSettings.models.optionalUnlimited')}
                  value={form.max_output_tokens || ''}
                  onChange={(e) =>
                    setForm((f) => ({
                      ...f,
                      max_output_tokens: e.target.value === '' ? 0 : Number(e.target.value),
                    }))
                  }
                />
              </div>
            </div>
            <div className="flex items-center justify-between rounded-md border px-3 py-2.5">
              <Label className="cursor-pointer">{t('systemSettings.models.setDefault')}</Label>
              <Switch
                checked={form.is_default}
                onCheckedChange={(checked) => setForm((f) => ({ ...f, is_default: checked }))}
              />
            </div>
            <div className="flex items-center justify-between rounded-md border px-3 py-2.5">
              <Label className="cursor-pointer">{t('systemSettings.common.enabled')}</Label>
              <Switch
                checked={form.enabled}
                onCheckedChange={(checked) => setForm((f) => ({ ...f, enabled: checked }))}
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDialogOpen(false)}>
                {t('systemSettings.common.cancel')}
              </Button>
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
            <AlertDialogDescription>
              {t('systemSettings.models.deleteDesc', { name: deleteTarget?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('systemSettings.common.cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleDeleteModel()} disabled={deleting}>
              {t('systemSettings.common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
