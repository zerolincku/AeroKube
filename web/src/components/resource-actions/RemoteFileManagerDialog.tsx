import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Archive, ArrowUp, ChevronRight, Download, File as FileIcon, FileText, Folder,
  FolderOpen, FolderPlus, Link2, Loader2, Pencil, RefreshCw, Save, Search, Trash2, Upload, X,
} from 'lucide-react';
import { toast } from 'sonner';
import type { RemoteFileEntry, RemoteFileListResult, RemoteFileUploadResult } from '@/api/modules/clusters';
import { formatBytes } from '@/lib/format';
import { Badge } from '@/components/ui/badge';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';

const MAX_UPLOAD_BYTES = 100 * 1024 * 1024;

function parentPathOf(p: string): string {
  const cleaned = p.replace(/\/+$/, '');
  if (!cleaned || cleaned === '/') return '/';
  const idx = cleaned.lastIndexOf('/');
  return idx <= 0 ? '/' : cleaned.slice(0, idx);
}

function joinRemotePath(base: string, name: string): string {
  const trimmedName = name.replace(/^\/+|\/+$/g, '');
  if (!trimmedName) return base || '/';
  const cleanBase = base.replace(/\/+$/, '');
  return `${cleanBase}/${trimmedName}`;
}

function buildBreadcrumbs(path: string): Array<{ label: string; path: string }> {
  const cleaned = path.replace(/\/+$/, '') || '/';
  if (cleaned === '/') return [{ label: '/', path: '/' }];
  const parts = cleaned.split('/').filter(Boolean);
  const crumbs: Array<{ label: string; path: string }> = [{ label: '/', path: '/' }];
  let acc = '';
  for (const part of parts) {
    acc += `/${part}`;
    crumbs.push({ label: part, path: acc });
  }
  return crumbs;
}

export interface RemoteFileManagerDialogProps {
  open: boolean; onOpenChange: (open: boolean) => void; title: string; subtitle?: string; initialPath?: string;
  listFiles: (dirPath: string) => Promise<RemoteFileListResult>;
  uploadFile: (destDir: string, file: File, onProgress?: (percent: number) => void) => Promise<RemoteFileUploadResult>;
  downloadFile: (filePath: string) => Promise<Blob>;
  onMkdir?: (dirPath: string) => Promise<void>;
  onDeleteFile?: (targetPath: string) => Promise<void>;
  onRenameFile?: (fromPath: string, toPath: string) => Promise<void>;
  onReadFile?: (filePath: string) => Promise<{ content: string; truncated?: boolean }>;
  onWriteFile?: (filePath: string, content: string) => Promise<void>;
  onDownloadArchive?: (dirPath: string) => Promise<Blob>;
}

export function RemoteFileManagerDialog({
  open, onOpenChange, title, subtitle, initialPath = '/',
  listFiles, uploadFile, downloadFile,
  onMkdir, onDeleteFile, onRenameFile, onReadFile, onWriteFile, onDownloadArchive,
}: RemoteFileManagerDialogProps) {
  const { t } = useTranslation();
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [currentPath, setCurrentPath] = useState(initialPath);
  const [pathInput, setPathInput] = useState(initialPath);
  const [searchQuery, setSearchQuery] = useState('');
  const [entries, setEntries] = useState<RemoteFileEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [uploading, setUploading] = useState(false);
  const [uploadPercent, setUploadPercent] = useState(0);
  const [downloadingPath, setDownloadingPath] = useState<string | null>(null);
  const [dragOver, setDragOver] = useState(false);

  const [pendingOverwrite, setPendingOverwrite] = useState<{ files: File[]; conflicts: string[] } | null>(null);
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [mkdirName, setMkdirName] = useState('');
  const [renamingEntry, setRenamingEntry] = useState<RemoteFileEntry | null>(null);
  const [renameValue, setRenameValue] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<RemoteFileEntry | null>(null);
  const [actionBusy, setActionBusy] = useState(false);

  const [editingFile, setEditingFile] = useState<{ path: string; name: string; content: string; truncated?: boolean } | null>(null);
  const [loadingFile, setLoadingFile] = useState(false);
  const [savingFile, setSavingFile] = useState(false);

  const loadDirectory = useCallback(async (targetPath: string) => {
    setLoading(true); setError('');
    try {
      const res = await listFiles(targetPath);
      setCurrentPath(res.path); setPathInput(res.path); setEntries(res.items ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('common.error'));
    } finally { setLoading(false); }
  }, [listFiles, t]);

  const handleDialogOpenChange = useCallback((nextOpen: boolean) => {
    if (!nextOpen) {
      setPendingOverwrite(null);
      setMkdirOpen(false);
      setRenamingEntry(null);
      setDeleteTarget(null);
      setEditingFile(null);
      setSearchQuery('');
    }
    onOpenChange(nextOpen);
  }, [onOpenChange]);

  useEffect(() => {
    if (!open) return;
    let active = true;
    const timer = window.setTimeout(() => { if (active) void loadDirectory(initialPath); }, 0);
    return () => { active = false; window.clearTimeout(timer); };
  }, [open, initialPath, loadDirectory]);

  const executeUploadFiles = async (files: File[]) => {
    for (const file of files) {
      if (file.size > MAX_UPLOAD_BYTES) { toast.error(t('fileTransfer.fileTooLarge', { name: file.name })); continue; }
      setUploading(true); setUploadPercent(0);
      try {
        const res = await uploadFile(currentPath, file, setUploadPercent);
        toast.success(t('fileTransfer.uploadSuccess', { path: res.path }));
      } catch (err) {
        toast.error(err instanceof Error ? err.message : t('common.error'));
      } finally { setUploading(false); setUploadPercent(0); }
    }
    if (fileInputRef.current) fileInputRef.current.value = '';
    await loadDirectory(currentPath);
  };

  const handleUploadFiles = async (fileList: FileList | null) => {
    if (!fileList?.length) return;
    const files = Array.from(fileList);
    const existingNames = new Set(entries.map((e) => e.name));
    const conflicts = files.filter((f) => existingNames.has(f.name)).map((f) => f.name);
    if (conflicts.length > 0) {
      setPendingOverwrite({ files, conflicts });
      return;
    }
    await executeUploadFiles(files);
  };

  const handleDownload = async (entry: RemoteFileEntry) => {
    setDownloadingPath(entry.path);
    try {
      const url = URL.createObjectURL(await downloadFile(entry.path));
      const a = Object.assign(document.createElement('a'), { href: url, download: entry.name });
      document.body.appendChild(a); a.click(); a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setDownloadingPath(null); }
  };

  const handleDownloadDirArchive = async (dirPath: string, name: string) => {
    if (!onDownloadArchive) return;
    setDownloadingPath(dirPath);
    try {
      const url = URL.createObjectURL(await onDownloadArchive(dirPath));
      const archiveName = `${name === '/' ? 'root' : name}.tar.gz`;
      const a = Object.assign(document.createElement('a'), { href: url, download: archiveName });
      document.body.appendChild(a); a.click(); a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setDownloadingPath(null); }
  };

  const handleCreateFolder = async () => {
    if (!onMkdir || !mkdirName.trim()) return;
    setActionBusy(true);
    try {
      await onMkdir(joinRemotePath(currentPath, mkdirName.trim()));
      setMkdirOpen(false);
      setMkdirName('');
      await loadDirectory(currentPath);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setActionBusy(false); }
  };

  const handleRenameSubmit = async () => {
    if (!onRenameFile || !renamingEntry || !renameValue.trim()) return;
    setActionBusy(true);
    try {
      const targetPath = joinRemotePath(parentPathOf(renamingEntry.path), renameValue.trim());
      await onRenameFile(renamingEntry.path, targetPath);
      setRenamingEntry(null);
      setRenameValue('');
      await loadDirectory(currentPath);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setActionBusy(false); }
  };

  const handleDeleteConfirm = async () => {
    if (!onDeleteFile || !deleteTarget) return;
    setActionBusy(true);
    try {
      await onDeleteFile(deleteTarget.path);
      setDeleteTarget(null);
      await loadDirectory(currentPath);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setActionBusy(false); }
  };

  const handleOpenFile = async (entry: RemoteFileEntry) => {
    if (!onReadFile) return;
    setLoadingFile(true);
    try {
      const res = await onReadFile(entry.path);
      setEditingFile({ path: entry.path, name: entry.name, content: res.content, truncated: res.truncated });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setLoadingFile(false); }
  };

  const handleSaveFile = async () => {
    if (!onWriteFile || !editingFile) return;
    setSavingFile(true);
    try {
      await onWriteFile(editingFile.path, editingFile.content);
      toast.success(t('fileTransfer.fileSaved', { defaultValue: 'File saved' }));
      setEditingFile(null);
      await loadDirectory(currentPath);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally { setSavingFile(false); }
  };

  const breadcrumbs = useMemo(() => buildBreadcrumbs(currentPath), [currentPath]);
  const filteredEntries = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((e) => e.name.toLowerCase().includes(q));
  }, [entries, searchQuery]);

  return (
    <Dialog open={open} onOpenChange={handleDialogOpenChange}>
      <DialogContent className="z-[70] flex max-h-[86vh] w-[94vw] flex-col overflow-hidden sm:max-w-4xl">
        <DialogHeader className="shrink-0">
          <DialogTitle className="flex flex-wrap items-center gap-2 font-mono">
            <FolderOpen className="h-4 w-4 text-primary" /><span>{title}</span>
            {subtitle && <Badge variant="secondary" className="font-mono text-xs font-normal">{subtitle}</Badge>}
          </DialogTitle>
          <DialogDescription>{t('fileTransfer.description')}</DialogDescription>
        </DialogHeader>

        {editingFile ? (
          <div className="flex min-h-[360px] flex-1 flex-col gap-3 overflow-hidden">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-2">
              <div className="flex min-w-0 items-center gap-2 font-mono text-xs">
                <FileText className="h-4 w-4 shrink-0 text-primary" />
                <span className="truncate font-semibold">{editingFile.path}</span>
                {editingFile.truncated && (
                  <Badge variant="outline" className="text-[10px] text-amber-600 dark:text-amber-400">
                    {t('fileTransfer.truncatedFile', { defaultValue: 'Truncated' })}
                  </Badge>
                )}
              </div>
              <div className="flex items-center gap-2">
                <Button type="button" size="sm" variant="outline" disabled={savingFile} onClick={() => setEditingFile(null)}>
                  {t('common.actions.cancel')}
                </Button>
                {onWriteFile && !editingFile.truncated && (
                  <Button type="button" size="sm" disabled={savingFile} onClick={() => void handleSaveFile()}>
                    <Save className="mr-1.5 h-3.5 w-3.5" />{t('common.actions.saveChanges')}
                  </Button>
                )}
              </div>
            </div>
            <textarea
              value={editingFile.content}
              readOnly={!onWriteFile || Boolean(editingFile.truncated)}
              onChange={(e) => setEditingFile((prev) => prev ? { ...prev, content: e.target.value } : prev)}
              className="aero-scroll-dark min-h-0 flex-1 resize-none rounded-lg border bg-zinc-950 p-3 font-mono text-xs leading-relaxed text-zinc-100 focus:outline-none focus:ring-2 focus:ring-ring"
            />
          </div>
        ) : (
          <>
            <form className="flex shrink-0 flex-wrap items-center gap-2" onSubmit={(e) => { e.preventDefault(); void loadDirectory(pathInput.trim() || '/'); }}>
              <Button type="button" variant="outline" size="icon" className="h-9 w-9 shrink-0" disabled={loading || currentPath === '/'} onClick={() => void loadDirectory(parentPathOf(currentPath))} title={t('fileTransfer.parentDir')}><ArrowUp className="h-4 w-4" /></Button>
              <Input value={pathInput} onChange={(e) => setPathInput(e.target.value)} placeholder="/" className="h-9 min-w-[180px] flex-1 font-mono text-xs" />
              <Button type="submit" variant="outline" size="sm" disabled={loading}>{t('fileTransfer.go')}</Button>
              <Button type="button" variant="outline" size="icon" className="h-9 w-9 shrink-0" disabled={loading} onClick={() => void loadDirectory(currentPath)} title={t('common.refresh')}><RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} /></Button>
              {onMkdir && (
                <Button type="button" variant="outline" size="sm" onClick={() => { setMkdirOpen((v) => !v); setMkdirName(''); }}>
                  <FolderPlus className="mr-1.5 h-4 w-4" />{t('fileTransfer.newFolder', { defaultValue: 'New Folder' })}
                </Button>
              )}
              {onDownloadArchive && (
                <Button type="button" variant="outline" size="sm" disabled={downloadingPath === currentPath} onClick={() => void handleDownloadDirArchive(currentPath, currentPath.split('/').filter(Boolean).pop() || 'root')}>
                  <Archive className="mr-1.5 h-4 w-4" />{t('fileTransfer.downloadArchive', { defaultValue: 'Archive' })}
                </Button>
              )}
              <input ref={fileInputRef} type="file" multiple className="hidden" onChange={(e) => void handleUploadFiles(e.target.files)} />
              <Button type="button" size="sm" disabled={uploading} onClick={() => fileInputRef.current?.click()}>
                {uploading ? <Loader2 className="mr-1.5 h-4 w-4 animate-spin" /> : <Upload className="mr-1.5 h-4 w-4" />}
                {uploading ? t('fileTransfer.uploading', { percent: uploadPercent }) : t('fileTransfer.upload')}
              </Button>
            </form>

            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
              <nav aria-label={t('fileTransfer.breadcrumbs', { defaultValue: 'Path breadcrumbs' })} className="flex flex-wrap items-center gap-1 font-mono text-xs">
                {breadcrumbs.map((crumb, idx) => (
                  <Fragment key={crumb.path}>
                    {idx > 0 && <ChevronRight className="h-3 w-3 text-muted-foreground" />}
                    <button
                      type="button"
                      onClick={() => void loadDirectory(crumb.path)}
                      className={`rounded px-1.5 py-0.5 transition-colors hover:bg-muted ${crumb.path === currentPath ? 'font-semibold text-foreground' : 'text-muted-foreground hover:text-foreground'}`}
                    >
                      {crumb.label}
                    </button>
                  </Fragment>
                ))}
              </nav>
              <div className="relative w-full sm:w-56">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder={t('fileTransfer.searchPlaceholder', { defaultValue: 'Filter files...' })}
                  className="h-8 pl-8 pr-7 text-xs"
                />
                {searchQuery && (
                  <button type="button" aria-label={t('pods.terminal.clear')} onClick={() => setSearchQuery('')} className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground">
                    <X className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            </div>

            {mkdirOpen && onMkdir && (
              <div className="flex shrink-0 flex-wrap items-center gap-2 rounded-lg border bg-muted/20 p-2.5">
                <Input
                  value={mkdirName}
                  onChange={(e) => setMkdirName(e.target.value)}
                  placeholder={t('fileTransfer.newFolderPlaceholder', { defaultValue: 'Folder name...' })}
                  className="h-8 min-w-[180px] flex-1 font-mono text-xs"
                />
                <Button type="button" size="sm" disabled={actionBusy || !mkdirName.trim()} onClick={() => void handleCreateFolder()}>
                  {t('rbac.confirm')}
                </Button>
                <Button type="button" size="sm" variant="outline" disabled={actionBusy} onClick={() => setMkdirOpen(false)}>
                  {t('common.actions.cancel')}
                </Button>
              </div>
            )}

            {renamingEntry && onRenameFile && (
              <div className="flex shrink-0 flex-wrap items-center gap-2 rounded-lg border bg-muted/20 p-2.5 text-xs">
                <span className="font-mono text-muted-foreground">{t('fileTransfer.renameLabel', { defaultValue: 'Rename' })}: {renamingEntry.name} →</span>
                <Input
                  value={renameValue}
                  onChange={(e) => setRenameValue(e.target.value)}
                  className="h-8 min-w-[160px] flex-1 font-mono text-xs"
                />
                <Button type="button" size="sm" disabled={actionBusy || !renameValue.trim()} onClick={() => void handleRenameSubmit()}>
                  {t('rbac.confirm')}
                </Button>
                <Button type="button" size="sm" variant="outline" disabled={actionBusy} onClick={() => setRenamingEntry(null)}>
                  {t('common.actions.cancel')}
                </Button>
              </div>
            )}

            {deleteTarget && onDeleteFile && (
              <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-2.5 text-xs">
                <span className="text-destructive">
                  {t('fileTransfer.deleteConfirm', { name: deleteTarget.name, defaultValue: 'Confirm deleting "{{name}}"?' })}
                </span>
                <div className="flex items-center gap-2">
                  <Button type="button" size="sm" variant="outline" disabled={actionBusy} onClick={() => setDeleteTarget(null)}>{t('common.actions.cancel')}</Button>
                  <Button type="button" size="sm" variant="destructive" disabled={actionBusy} onClick={() => void handleDeleteConfirm()}>{t('rbac.delete')}</Button>
                </div>
              </div>
            )}

            {pendingOverwrite && (
              <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-2.5 text-xs">
                <span className="text-amber-800 dark:text-amber-200">
                  {t('fileTransfer.overwriteConfirm', {
                    files: pendingOverwrite.conflicts.join(', '),
                    defaultValue: 'The following file(s) already exist and will be overwritten: {{files}}',
                  })}
                </span>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      setPendingOverwrite(null);
                      if (fileInputRef.current) fileInputRef.current.value = '';
                    }}
                  >
                    {t('common.actions.cancel')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => {
                      const filesToUpload = pendingOverwrite.files;
                      setPendingOverwrite(null);
                      void executeUploadFiles(filesToUpload);
                    }}
                  >
                    {t('fileTransfer.overwriteBtn', { defaultValue: 'Overwrite & Upload' })}
                  </Button>
                </div>
              </div>
            )}

            {uploading && <div className="h-1.5 w-full shrink-0 overflow-hidden rounded-full bg-muted"><div className="h-full bg-primary transition-all" style={{ width: `${Math.max(uploadPercent, 5)}%` }} /></div>}

            <div
              className={`min-h-[320px] flex-1 overflow-auto rounded-lg border transition-colors ${dragOver ? 'border-primary bg-primary/5' : 'bg-background'}`}
              onDragOver={(e) => { e.preventDefault(); setDragOver(true); }}
              onDragLeave={() => setDragOver(false)}
              onDrop={(e) => { e.preventDefault(); setDragOver(false); void handleUploadFiles(e.dataTransfer.files); }}
            >
              {error ? <div className="p-6 text-center text-sm text-destructive">{error}</div>
                : loading && !entries.length ? <div className="flex items-center justify-center py-16 text-sm text-muted-foreground"><Loader2 className="mr-2 h-4 w-4 animate-spin" />{t('common.loading')}</div>
                : !filteredEntries.length ? <div className="py-16 text-center text-sm text-muted-foreground">{t('fileTransfer.emptyDir')}</div>
                : (
                  <Table className="text-xs">
                    <TableHeader className="sticky top-0 bg-muted/60 text-muted-foreground backdrop-blur">
                      <TableRow>
                        <TableHead className="h-9 px-3 py-2">{t('fileTransfer.columns.name')}</TableHead>
                        <TableHead className="h-9 w-24 px-3 py-2">{t('fileTransfer.columns.size')}</TableHead>
                        <TableHead className="h-9 w-28 px-3 py-2">{t('fileTransfer.columns.mode')}</TableHead>
                        <TableHead className="h-9 w-36 px-3 py-2">{t('fileTransfer.columns.modTime')}</TableHead>
                        <TableHead className="h-9 px-3 py-2 text-right">{t('fileTransfer.columns.action')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {filteredEntries.map((entry) => (
                        <TableRow key={entry.path}>
                          <TableCell className="h-auto px-3 py-2 font-mono">
                            {entry.is_dir ? (
                              <button type="button" onClick={() => void loadDirectory(entry.path)} className="inline-flex items-center gap-1.5 text-left font-medium text-primary hover:underline">
                                <Folder className="h-3.5 w-3.5 shrink-0 text-amber-500" /><span className="break-all">{entry.name}/</span>
                              </button>
                            ) : (
                              <span className="inline-flex items-center gap-1.5 text-foreground">
                                {entry.is_symlink ? <Link2 className="h-3.5 w-3.5 shrink-0 text-sky-500" /> : <FileIcon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
                                <span className="break-all">{entry.name}</span>
                              </span>
                            )}
                          </TableCell>
                          <TableCell className="h-auto whitespace-nowrap px-3 py-2 font-mono text-muted-foreground">{entry.is_dir ? '—' : formatBytes(entry.size)}</TableCell>
                          <TableCell className="h-auto whitespace-nowrap px-3 py-2 font-mono text-muted-foreground">{entry.mode}</TableCell>
                          <TableCell className="h-auto whitespace-nowrap px-3 py-2 font-mono text-muted-foreground">{entry.mod_time || '—'}</TableCell>
                          <TableCell className="h-auto px-3 py-2 text-right">
                            <div className="inline-flex items-center justify-end gap-1">
                              {entry.is_symlink && (
                                <Badge variant="outline" className="text-[10px] text-muted-foreground">
                                  {t('fileTransfer.symlinkLabel', { defaultValue: 'Symlink' })}
                                </Badge>
                              )}
                              {!entry.is_dir && !entry.is_symlink && onReadFile && (
                                <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" disabled={loadingFile} onClick={() => void handleOpenFile(entry)}>
                                  <FileText className="mr-1 h-3.5 w-3.5" />{onWriteFile ? t('fileTransfer.edit', { defaultValue: 'Edit' }) : t('fileTransfer.view', { defaultValue: 'View' })}
                                </Button>
                              )}
                              {!entry.is_dir && !entry.is_symlink && (
                                <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" disabled={downloadingPath === entry.path} onClick={() => void handleDownload(entry)}>
                                  {downloadingPath === entry.path ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <><Download className="mr-1 h-3.5 w-3.5" />{t('fileTransfer.download')}</>}
                                </Button>
                              )}
                              {entry.is_dir && onDownloadArchive && (
                                <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" disabled={downloadingPath === entry.path} onClick={() => void handleDownloadDirArchive(entry.path, entry.name)}>
                                  <Archive className="mr-1 h-3.5 w-3.5" />{t('fileTransfer.archive', { defaultValue: 'tar.gz' })}
                                </Button>
                              )}
                              {onRenameFile && (
                                <Button type="button" variant="ghost" size="icon" className="h-7 w-7" title={t('fileTransfer.renameLabel', { defaultValue: 'Rename' })} aria-label={t('fileTransfer.renameLabel', { defaultValue: 'Rename' })} onClick={() => { setRenamingEntry(entry); setRenameValue(entry.name); }}>
                                  <Pencil className="h-3.5 w-3.5" />
                                </Button>
                              )}
                              {onDeleteFile && (
                                <Button type="button" variant="ghost" size="icon" className="h-7 w-7 text-destructive hover:text-destructive" title={t('rbac.delete')} aria-label={t('rbac.delete')} onClick={() => setDeleteTarget(entry)}>
                                  <Trash2 className="h-3.5 w-3.5" />
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                )}
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
