import { resources } from '@/i18n/resources';
import { auditActions } from '@/pages/rbac/audit-display';
import { readFileSync, readdirSync, statSync } from 'fs';
import { join, resolve } from 'path';

type TranslationTree = Record<string, unknown>;

const isObjectTree = (value: unknown): value is TranslationTree =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

const flattenMap = (tree: TranslationTree, prefix = ''): Record<string, string> => {
  const out: Record<string, string> = {};

  Object.entries(tree).forEach(([key, value]) => {
    const next = prefix ? `${prefix}.${key}` : key;
    if (isObjectTree(value)) {
      Object.assign(out, flattenMap(value, next));
      return;
    }
    out[next] = String(value ?? '');
  });

  return out;
};

const extractPlaceholders = (text: string): string[] =>
  [...text.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort();

function getAllSourceFiles(dirPath: string, arrayOfFiles: string[] = []): string[] {
  const files = readdirSync(dirPath);

  files.forEach((file: string) => {
    const fullPath = join(dirPath, file);
    if (statSync(fullPath).isDirectory()) {
      if (!['node_modules', 'test', 'i18n'].includes(file)) {
        arrayOfFiles = getAllSourceFiles(fullPath, arrayOfFiles);
      }
    } else if (fullPath.endsWith('.ts') || fullPath.endsWith('.tsx')) {
      arrayOfFiles.push(fullPath);
    }
  });

  return arrayOfFiles;
}

describe('i18n locale keys', () => {
  const enMap = flattenMap(resources.en.translation as TranslationTree);
  const zhMap = flattenMap(resources['zh-CN'].translation as TranslationTree);
  const enKeys = new Set(Object.keys(enMap));
  const zhKeys = new Set(Object.keys(zhMap));

  it('keeps en and zh-CN translation key sets in sync', () => {
    const missingInZh = [...enKeys].filter((key) => !zhKeys.has(key));
    const extraInZh = [...zhKeys].filter((key) => !enKeys.has(key));

    expect(missingInZh).toEqual([]);
    expect(extraInZh).toEqual([]);
  });

  it('ensures no empty translations and matching interpolation placeholders between en and zh-CN', () => {
    const emptyKeys: string[] = [];
    const placeholderMismatches: string[] = [];

    for (const key of enKeys) {
      if (!enMap[key].trim()) emptyKeys.push(`en:${key}`);
      if (!zhMap[key]?.trim()) emptyKeys.push(`zh-CN:${key}`);

      const enVars = extractPlaceholders(enMap[key]).join(',');
      const zhVars = extractPlaceholders(zhMap[key] ?? '').join(',');
      if (enVars !== zhVars) {
        placeholderMismatches.push(`${key} (en=[${enVars}] vs zh-CN=[${zhVars}])`);
      }
    }

    expect(emptyKeys).toEqual([]);
    expect(placeholderMismatches).toEqual([]);
  });

  it('ensures all static t() keys and route labelKey references exist in locales', () => {
    const srcDir = resolve(__dirname, '../');
    const files = getAllSourceFiles(srcDir);

    const keyRegex = /\bt\(\s*['"]([^'"]+)['"]/g;
    const labelKeyRegex = /\blabelKey:\s*['"]([^'"]+)['"]/g;
    const missingKeys = new Set<string>();

    files.forEach((file) => {
      const content = readFileSync(file, 'utf-8');
      const relativePath = file.split('/src/')[1] || file;

      for (const regex of [keyRegex, labelKeyRegex]) {
        let match;
        while ((match = regex.exec(content)) !== null) {
          const key = match[1];
          if (!enKeys.has(key) || !zhKeys.has(key)) {
            missingKeys.add(`${key} (in ${relativePath})`);
          }
        }
      }
    });

    expect(Array.from(missingKeys)).toEqual([]);
  });

  it('ensures all dynamic key families (sidebar groups, audits, resource pages, statuses) exist in locales', () => {
    const requiredDynamicKeys: string[] = [
      ...['workspace', 'infra', 'workloads', 'network', 'config', 'storage', 'extensions', 'clusterGovernance', 'governance', 'system'].map(
        (g) => `sidebar.groups.${g}`,
      ),
      ...auditActions.map((a) => `rbac.audit.actions.${a.replaceAll('.', '_')}`),
      ...['deployments', 'statefulsets', 'daemonsets', 'jobs', 'cronjobs'].flatMap((k) => [
        `workloads.pages.${k}.nav`,
        `workloads.pages.${k}.title`,
        `workloads.pages.${k}.subtitle`,
        `workloads.pages.${k}.searchPlaceholder`,
      ]),
      ...['services', 'ingresses', 'configmaps', 'secrets', 'pvcs', 'storageclasses'].flatMap(
        (k) => [
          `k8sResources.pages.${k}.nav`,
          `k8sResources.pages.${k}.title`,
          `k8sResources.pages.${k}.subtitle`,
          `k8sResources.pages.${k}.searchPlaceholder`,
        ],
      ),
      ...[
        'httproutes',
        'gateways',
        'gatewayclasses',
        'grpcroutes',
        'tcproutes',
        'tlsroutes',
        'referencegrants',
        'backendtlspolicies',
      ].map((k) => `k8sResources.gatewayApi.searchPlaceholder.${k}`),
      ...['bound', 'pending', 'lost', 'terminating'].map((s) => `k8sResources.pvcStatus.${s}`),
      ...['connected', 'connecting', 'disconnected'].map((s) => `pods.terminal.status.${s}`),
    ];

    const missing = requiredDynamicKeys.filter((k) => !enKeys.has(k) || !zhKeys.has(k));
    expect(missing).toEqual([]);
  });
});
