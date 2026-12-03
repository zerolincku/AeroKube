import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AiMarkdown } from './AiMarkdown';

describe('AiMarkdown link sanitization', () => {
  it('allows https, internal slash, and hash links with safe external attributes', () => {
    render(
      <AiMarkdown
        content={[
          '[External](https://example.com/docs)',
          '[Internal](/clusters/c1)',
          '[Anchor](#section-1)',
        ].join(' ')}
      />,
    );

    const ext = screen.getByRole('link', { name: 'External' });
    expect(ext).toHaveAttribute('href', 'https://example.com/docs');
    expect(ext).toHaveAttribute('target', '_blank');
    expect(ext).toHaveAttribute('rel', 'noopener noreferrer');

    const internal = screen.getByRole('link', { name: 'Internal' });
    expect(internal).toHaveAttribute('href', '/clusters/c1');
    expect(internal).not.toHaveAttribute('target');
    expect(internal).not.toHaveAttribute('rel');

    const anchor = screen.getByRole('link', { name: 'Anchor' });
    expect(anchor).toHaveAttribute('href', '#section-1');
    expect(anchor).not.toHaveAttribute('target');
  });

  it('blocks protocol-relative, javascript, and data URLs', () => {
    render(
      <AiMarkdown
        content={[
          '[ProtoRel](//evil.example/steal)',
          '[JsLink](javascript:alert(1))',
          '[DataLink](data:text/html,hi)',
        ].join(' ')}
      />,
    );

    for (const label of ['ProtoRel', 'JsLink', 'DataLink']) {
      const link = screen.getByRole('link', { name: label });
      expect(link).toHaveAttribute('href', '#');
      expect(link).not.toHaveAttribute('target');
      expect(link).not.toHaveAttribute('rel');
    }
  });
});
