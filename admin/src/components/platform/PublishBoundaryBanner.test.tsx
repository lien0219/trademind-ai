import { DRAFT_CAPABILITY } from '@/constants/publishLabels';
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { releaseGateConclusionLabel } from '@/constants/platformRuntime';
import DouyinE2EPrecheckBanner from './DouyinE2EPrecheckBanner';
import PublishBoundaryBanner from './PublishBoundaryBanner';

describe('platform status messages', () => {
  it('shows a single connection warning only when the check is blocked', () => {
    const { rerender } = render(<DouyinE2EPrecheckBanner blockedByCredentials={false} compact />);
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    rerender(<DouyinE2EPrecheckBanner blockedByCredentials compact />);
    expect(screen.getByRole('alert')).toHaveTextContent('核对应用凭证和店铺授权');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('explains each draft destination once without guessing credential status', () => {
    const local = { capability: DRAFT_CAPABILITY.local };
    const platform = { capability: DRAFT_CAPABILITY.platform };
    const { rerender } = render(<PublishBoundaryBanner items={[{ capability: 'disabled' }]} />);
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    rerender(<PublishBoundaryBanner items={[local]} />);
    expect(screen.getByRole('alert')).toHaveTextContent('不会提交到平台');
    expect(screen.queryByText(/不会自动上架/)).not.toBeInTheDocument();
    rerender(<PublishBoundaryBanner items={[local, local, platform]} />);
    expect(screen.getAllByText(/不会提交到平台/)).toHaveLength(1);
    expect(screen.getByRole('alert')).toHaveTextContent('不会自动上架');
    expect(screen.getByRole('alert')).not.toHaveTextContent(/抖店|凭证|验收|发布候选/);
  });

  it('maps both release check formats and keeps unknown results distinct', () => {
    expect(releaseGateConclusionLabel('Release Candidate')).toBe('尚未满足发布条件');
    expect(releaseGateConclusionLabel('发布候选')).toBe('尚未满足发布条件');
    expect(releaseGateConclusionLabel('灰度发布就绪')).toBe('可灰度发布');
    expect(releaseGateConclusionLabel('unknown')).toBe('状态未知');
  });
});
