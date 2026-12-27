import type { AxiosRequestConfig, AxiosResponse } from 'axios';
import instance from '@/api/axios';
import { normalizeApiError } from '@/api/error';
import type { PageResponse } from '@/api/types';

type QueryParams = Record<string, string | number | boolean | null | undefined>;

const request = async <T>(config: AxiosRequestConfig): Promise<T> => {
  try {
    return (await instance.request<T, AxiosResponse<T>>(config)).data;
  } catch (error) {
    throw normalizeApiError(error);
  }
};

export const SKIP_ERR = { skipGlobalError: true } as const;
export const LONG_OP_TIMEOUT = 60_000;
export const TRANSFER_TIMEOUT = 5 * 60_000;

export const apiClient = {
  get: <T>(url: string, config?: AxiosRequestConfig) => request<T>({ ...config, method: 'get', url }),
  getPage: <TData>(url: string, params?: QueryParams, config?: AxiosRequestConfig) =>
    request<PageResponse<TData>>({ ...config, method: 'get', url, params }),
  post: <TResponse, TBody = unknown>(url: string, data?: TBody, config?: AxiosRequestConfig) =>
    request<TResponse>({ ...config, method: 'post', url, data }),
  put: <TResponse, TBody = unknown>(url: string, data?: TBody, config?: AxiosRequestConfig) =>
    request<TResponse>({ ...config, method: 'put', url, data }),
  patch: <TResponse, TBody = unknown>(url: string, data?: TBody, config?: AxiosRequestConfig) =>
    request<TResponse>({ ...config, method: 'patch', url, data }),
  delete: <T>(url: string, config?: AxiosRequestConfig) => request<T>({ ...config, method: 'delete', url }),
  upload: <T>(url: string, fields: Record<string, string | undefined>, file: File, onProgress?: (percent: number) => void) => {
    const form = new FormData();
    Object.entries(fields).forEach(([k, v]) => { if (v !== undefined && v !== '') form.append(k, v); });
    form.append('file', file);
    return request<T>({
      method: 'post',
      url,
      data: form,
      ...SKIP_ERR,
      timeout: TRANSFER_TIMEOUT,
      headers: { 'Content-Type': 'multipart/form-data' },
      onUploadProgress: (evt) => {
        if (onProgress && evt.total) onProgress(Math.min(100, Math.round((evt.loaded * 100) / evt.total)));
      },
    });
  },
};
