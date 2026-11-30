import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';
import { Label } from '@/components/ui/label';
import { InfoTooltip } from '@/components/ui/info-tooltip';

interface FormFieldProps {
  label: ReactNode;
  tooltip?: ReactNode;
  htmlFor?: string;
  action?: ReactNode;
  hint?: ReactNode;
  className?: string;
  labelClassName?: string;
  children: ReactNode;
}

/**
 * 统一表单字段容器（基于 .ui-field 弹性列布局）。
 * 彻底隔离原生 input 与 Radix Select 等异步/隐藏子节点之间的外边距塌陷差异，
 * 确保同行并排控件在任意网格列中拥有完全一致的顶/底边与宽度对齐。
 */
export function FormField({
  label,
  tooltip,
  htmlFor,
  action,
  hint,
  className,
  labelClassName,
  children,
}: FormFieldProps) {
  const labelNode = (
    <span className="inline-flex items-center gap-1">
      <Label htmlFor={htmlFor} className={labelClassName}>
        {label}
      </Label>
      {tooltip && <InfoTooltip content={tooltip} />}
    </span>
  );

  return (
    <div className={cn('ui-field', className)}>
      {action ? (
        <div className="flex items-center justify-between gap-2">
          {labelNode}
          {action}
        </div>
      ) : (
        labelNode
      )}
      {children}
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
}
