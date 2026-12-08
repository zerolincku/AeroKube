import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  ArrowUp,
  Download,
  File as FileIcon,
  Folder,
  FolderOpen,
  Link2,
  Loader2,
  RefreshCw,
  Upload,
} from 'lucide-react';
import { toast } from 'sonner';
import type {
  RemoteFileEntry,
  RemoteFileListResult,
  RemoteFileUploadResult,
} from '@/api/modules/clusters';
import { Badge } from '@/components/ui/badge';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

const MAX_UPLOAD_BYTES = 100 * 1024 * 1024; // 100MB

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let val = bytes / 1024;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(val >= 10 ? 1 : 2)} ${units[idx]}`;
}

function parentPathOf(p: string): string {
  const cleaned = p.replace(/\/+$/, '');
  if (!cleaned || cleaned === '/') return '/';
  const idx = cleaned.lastIndexOf('/');
  return idx <= 0 ? '/' : cleaned.slice(0, idx);
}

export interface RemoteFileManagerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  subtitle?: string;
  initialPath?: string;
  listFiles: (dirPath: string) => Promise<RemoteFileListResult>;
  uploadFile: (
    destDir: string,
    file: File,
    onProgress?: (percent: number) => void,
  ) => Promise<RemoteFileUploadResult>;
  downloadFile: (filePath: string) => Promise<Blob>;
}

export function RemoteFileManagerDialog({
  open,
  onOpenChange,
  title,
  subtitle,
  initialPath = '/',
  listFiles,
  uploadFile,
  downloadFile,
}: RemoteFileManagerDialogProps) {
  const { t } = useTranslation();
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [currentPath, setCurrentPath] = useState(initialPath);
  const [pathInput, setPathInput] = useState(initialPath);
  const [entries, setEntries] = useState<RemoteFileEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [uploading, setUploading] = useState(false);
  const [uploadPercent, setUploadPercent] = useState(0);
  const [downloadingPath, setDownloadingPath] = useState<string | null>(null);
  const [dragOver, setDragOver] = useState(false);

  const loadDirectory = useCallback(
    async (targetPath: string) => {
      setLoading(true);
      setError('');
      try {
        const res = await listFiles(targetPath);
        setCurrentPath(res.path);
        setPathInput(res.path);
        setEntries(res.items ?? []);
      } catch (err) {
        setError(err instanceof Error ? err.message : t('common.error'));
      } finally {
        setLoading(false);
      }
    },
    [listFiles, t],
  );

  useEffect(() => {
    if (!open) return;
    let active = true;
    const timer = window.setTimeout(() => {
      if (!active) return;
      void loadDirectory(initialPath);
    }, 0);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [open, initialPath, loadDirectory]);

  const handleUploadFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    const files = Array.from(fileList);
    for (const file of files) {
      if (file.size > MAX_UPLOAD_BYTES) {
        toast.error(t('fileTransfer.fileTooLarge', { name: file.name }));
        continue;
      }
      setUploading(true);
      setUploadPercent(0);
      try {
        const res = await uploadFile(currentPath, file, setUploadPercent);
        toast.success(t('fileTransfer.uploadSuccess', { path: res.path }));
      } catch (err) {
        toast.error(err instanceof Error ? err.message : t('common.error'));
      } finally {
        setUploading(false);
        setUploadPercent(0);
      }
    }
    if (fileInputRef.current) {
      fileInputRef.current.value = '';
    }
    await loadDirectory(currentPath);
  };

  const handleDownload = async (entry: RemoteFileEntry) => {
    setDownloadingPath(entry.path);
    try {
      const blob = await downloadFile(entry.path);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = entry.name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('common.error'));
    } finally {
      setDownloadingPath(null);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="z-[70] flex max-h-[86vh] w-[94vw] flex-col overflow-hidden sm:max-w-4xl">
        <DialogHeader className="shrink-0">
          <DialogTitle className="flex flex-wrap items-center gap-2 font-mono">
            <FolderOpen className="h-4 w-4 text-primary" />
            <span>{title}</span>
            {subtitle && (
              <Badge variant="secondary" className="font-mono text-xs font-normal">
                {subtitle}
              </Badge>
            )}
          </DialogTitle>
          <DialogDescription>{t('fileTransfer.description')}</DialogDescription>
        </DialogHeader>

        {/* 路径导航与操作工具栏 */}
        <form
          className="flex shrink-0 flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void loadDirectory(pathInput.trim() || '/');
          }}
        >
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-9 w-9 shrink-0"
            disabled={loading || currentPath === '/'}
            onClick={() => void loadDirectory(parentPathOf(currentPath))}
            title={t('fileTransfer.parentDir')}
          >
            <ArrowUp className="h-4 w-4" />
          </Button>

          <Input
            value={pathInput}
            onChange={(e) => setPathInput(e.target.value)}
            placeholder="/"
            className="h-9 min-w-[200px] flex-1 font-mono text-xs"
          />

          <Button type="submit" variant="outline" size="sm" disabled={loading}>
            {t('fileTransfer.go')}
          </Button>

          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-9 w-9 shrink-0"
            disabled={loading}
            onClick={() => void loadDirectory(currentPath)}
            title={t('common.refresh')}
          >
            <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          </Button>

          <input
            ref={fileInputRef}
            type="file"
            multiple
            className="hidden"
            onChange={(e) => void handleUploadFiles(e.target.files)}
          />
          <Button
            type="button"
            size="sm"
            disabled={uploading}
            onClick={() => fileInputRef.current?.click()}
          >
            {uploading ? (
              <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
            ) : (
              <Upload className="mr-1.5 h-4 w-4" />
            )}
            {uploading
              ? t('fileTransfer.uploading', { percent: uploadPercent })
              : t('fileTransfer.upload')}
          </Button>
        </form>

        {/* 上传进度条 */}
        {uploading && (
          <div className="h-1.5 w-full shrink-0 overflow-hidden rounded-full bg-muted">
            <div
              className="h-full bg-primary transition-all"
              style={{ width: `${Math.max(uploadPercent, 5)}%` }}
            />
          </div>
        )}

        {/* 文件列表与拖拽上传区 */}
        <div
          className={`min-h-[320px] flex-1 overflow-auto rounded-lg border transition-colors ${
            dragOver ? 'border-primary bg-primary/5' : 'bg-background'
          }`}
          onDragOver={(e) => {
            e.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragOver(false);
            void handleUploadFiles(e.dataTransfer.files);
          }}
        >
          {error ? (
            <div className="p-6 text-center text-sm text-destructive">{error}</div>
          ) : loading && entries.length === 0 ? (
            <div className="flex items-center justify-center py-16 text-sm text-muted-foreground">
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              {t('common.loading')}
            </div>
          ) : entries.length === 0 ? (
            <div className="py-16 text-center text-sm text-muted-foreground">
              {t('fileTransfer.emptyDir')}
            </div>
          ) : (
            <Table className="text-xs">
              <TableHeader className="sticky top-0 bg-muted/60 text-muted-foreground backdrop-blur">
                <TableRow>
                  <TableHead className="h-9 px-3 py-2">{t('fileTransfer.columns.name')}</TableHead>
                  <TableHead className="h-9 w-24 px-3 py-2">{t('fileTransfer.columns.size')}</TableHead>
                  <TableHead className="h-9 w-28 px-3 py-2">{t('fileTransfer.columns.mode')}</TableHead>
                  <TableHead className="h-9 w-36 px-3 py-2">{t('fileTransfer.columns.modTime')}</TableHead>
                  <TableHead className="h-9 w-24 px-3 py-2 text-right">
                    {t('fileTransfer.columns.action')}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {entries.map((entry) => (
                  <TableRow key={entry.path}>
                    <TableCell className="h-auto px-3 py-2 font-mono">
                      {entry.is_dir ? (
                        <button
                          type="button"
                          onClick={() => void loadDirectory(entry.path)}
                          className="inline-flex items-center gap-1.5 text-left font-medium text-primary hover:underline"
                        >
                          <Folder className="h-3.5 w-3.5 shrink-0 text-amber-500" />
                          <span className="break-all">{entry.name}/</span>
                        </button>
                      ) : (
                        <span className="inline-flex items-center gap-1.5 text-foreground">
                          {entry.is_symlink ? (
                            <Link2 className="h-3.5 w-3.5 shrink-0 text-sky-500" />
                          ) : (
                            <FileIcon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                          )}
                          <span className="break-all">{entry.name}</span>
                        </span>
                      )}
                    </TableCell>
                    <TableCell className="h-auto whitespace-nowrap px-3 py-2 font-mono text-muted-foreground">
                      {entry.is_dir ? '—' : formatBytes(entry.size)}
                    </TableCell>
                    <TableCell className="h-auto whitespace-nowrap px-3 py-2 font-mono text-muted-foreground">
                      {entry.mode}
                    </TableCell>
                    <TableCell className="h-auto whitespace-nowrap px-3 py-2 font-mono text-muted-foreground">
                      {entry.mod_time || '—'}
                    </TableCell>
                    <TableCell className="h-auto px-3 py-2 text-right">
                      {!entry.is_dir && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="h-7 px-2 text-xs"
                          disabled={downloadingPath === entry.path}
                          onClick={() => void handleDownload(entry)}
                        >
                          {downloadingPath === entry.path ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <>
                              <Download className="mr-1 h-3.5 w-3.5" />
                              {t('fileTransfer.download')}
                            </>
                          )}
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
