import type { ReactNode } from 'react';

export type OperationToolbarProps = {
  children: ReactNode;
  /** Context or filters before the actions; extra stays at the end of the row. */
  context?: ReactNode;
  extra?: ReactNode;
  className?: string;
};

/** Inline command bar for page headers, table toolbars, and compact action groups. */
export default function OperationToolbar({ children, context, extra, className }: OperationToolbarProps) {
  return (
    <div className={['tm-operation-toolbar', className].filter(Boolean).join(' ')}>
      {context ? <div className="tm-operation-toolbar__context">{context}</div> : null}
      <div className="tm-operation-toolbar__main">{children}</div>
      {extra ? <div className="tm-operation-toolbar__extra">{extra}</div> : null}
    </div>
  );
}
