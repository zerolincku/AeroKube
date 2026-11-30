import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Cluster, ClusterEnvironment, ClusterPatchInput } from '@/api/modules/clusters';
import { Button } from '@/components/ui/button';
import { FormField } from '@/components/ui/form-field';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Alert, AlertDescription } from '@/components/ui/alert';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

interface ClusterEditDialogProps {
  cluster: Cluster | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSave: (clusterId: string, data: ClusterPatchInput) => Promise<void>;
}

function ClusterEditForm({
  cluster,
  onClose,
  onSave,
}: {
  cluster: Cluster;
  onClose: () => void;
  onSave: (clusterId: string, data: ClusterPatchInput) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState(cluster.name);
  const [environment, setEnvironment] = useState<ClusterEnvironment>(cluster.environment);
  const [region, setRegion] = useState(cluster.region);
  const [description, setDescription] = useState(cluster.description);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setErrorMsg(null);
    try {
      await onSave(cluster.id, {
        name: name.trim(),
        environment,
        region: region.trim(),
        description: description.trim(),
        version: cluster.version,
      });
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <FormField htmlFor="edit-cluster-name" label={t('clusters.form.name')}>
        <Input
          id="edit-cluster-name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          required
        />
      </FormField>

      <div className="grid gap-4 sm:grid-cols-2">
        <FormField htmlFor="edit-cluster-env" label={t('clusters.form.environment')}>
          <Select
            value={environment}
            onValueChange={(v) => setEnvironment(v as ClusterEnvironment)}
          >
            <SelectTrigger id="edit-cluster-env">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="dev">{t('clusters.env.dev')}</SelectItem>
              <SelectItem value="test">{t('clusters.env.test')}</SelectItem>
              <SelectItem value="staging">{t('clusters.env.staging')}</SelectItem>
              <SelectItem value="prod">{t('clusters.env.prod')}</SelectItem>
            </SelectContent>
          </Select>
        </FormField>
        <FormField htmlFor="edit-cluster-region" label={t('clusters.form.region')}>
          <Input
            id="edit-cluster-region"
            value={region}
            onChange={(e) => setRegion(e.target.value)}
          />
        </FormField>
      </div>

      <FormField htmlFor="edit-cluster-desc" label={t('clusters.form.description')}>
        <Textarea
          id="edit-cluster-desc"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          rows={3}
        />
      </FormField>

      {errorMsg && (
        <Alert variant="destructive">
          <AlertDescription className="text-xs">{errorMsg}</AlertDescription>
        </Alert>
      )}

      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('clusters.form.cancel')}
        </Button>
        <Button type="submit" disabled={submitting || !name.trim()}>
          {t('clusters.form.submitSave')}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function ClusterEditDialog({ cluster, open, onOpenChange, onSave }: ClusterEditDialogProps) {
  const { t } = useTranslation();
  if (!cluster) return null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('clusters.form.editTitle')}</DialogTitle>
          <DialogDescription>{t('clusters.form.editSubtitle')}</DialogDescription>
        </DialogHeader>
        {open && (
          <ClusterEditForm
            key={`${cluster.id}-${cluster.version}`}
            cluster={cluster}
            onClose={() => onOpenChange(false)}
            onSave={onSave}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
