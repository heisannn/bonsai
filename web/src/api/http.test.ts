import { afterEach, describe, expect, test, vi } from 'vitest';
import { downloadScoreReplay } from './client.gen';
import { replayDownloadUrl } from './http';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('http', () => {
  test('downloadScoreReplay returns a Blob for binary responses', async () => {
    const bytes = new Uint8Array([1, 2, 3, 4]);
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(bytes, {
          status: 200,
          headers: { 'Content-Type': 'application/x-osu-replay' },
        }),
      ),
    );

    const blob = await downloadScoreReplay(42);
    expect(blob).toBeInstanceOf(Blob);
    expect(blob.size).toBe(bytes.byteLength);
  });

  test('replayDownloadUrl uses the generated score download path', () => {
    expect(replayDownloadUrl(42)).toBe('/api/v2/scores/42/download');
  });
});
