import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { setLanguage } from '@/i18n';
import { CollectResultQualityTag } from './CollectResultQualityTag';

afterEach(() => {
  cleanup();
  setLanguage('zh-CN');
});

describe('CollectResultQualityTag', () => {
  it('shows localized missing fields and warning count for partial results', () => {
    setLanguage('en-US');
    render(
      <CollectResultQualityTag
        quality={{ status: 'partial', missingFields: ['price', 'skus', 'price'], warningCount: 2 }}
      />,
    );

    expect(screen.getByText('Fields to review')).toBeInTheDocument();
    expect(
      screen.getByLabelText('Fields to review: Missing fields: Price, Variants · Quality warnings: 2'),
    ).toBeInTheDocument();
  });

  it.each(['complete', 'unknown'] as const)('does not flag %s results for review', (status) => {
    const { container } = render(<CollectResultQualityTag quality={{ status }} />);
    expect(container).toBeEmptyDOMElement();
  });
});
