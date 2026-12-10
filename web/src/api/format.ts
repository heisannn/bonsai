import type { Mod, Ruleset, RulesetVariant } from './client.gen';

const integer = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });
const twoDecimals = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

const MISSING = '—';

export function formatPP(pp: number | null | undefined): string {
  if (pp === null || pp === undefined || !Number.isFinite(pp)) return MISSING;
  return `${integer.format(pp)}pp`;
}

// UserStatistics.hit_accuracy is 0–100 but Score.accuracy is 0–1.
export function formatAccuracy(
  value: number,
  scale: 'percent' | 'ratio' = 'percent',
): string {
  if (!Number.isFinite(value)) return MISSING;
  const percent = scale === 'ratio' ? value * 100 : value;
  return `${twoDecimals.format(percent)}%`;
}

export function formatScore(score: number): string {
  if (!Number.isFinite(score)) return MISSING;
  return integer.format(score);
}

export function formatPlayTime(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const days = Math.floor(total / 86_400);
  const hours = Math.floor((total % 86_400) / 3_600);
  const minutes = Math.floor((total % 3_600) / 60);
  const parts: string[] = [];
  if (days) parts.push(`${days}d`);
  if (days || hours) parts.push(`${hours}h`);
  parts.push(`${minutes}m`);
  return parts.join(' ');
}

export function formatLength(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const minutes = Math.floor(total / 60);
  const rest = total % 60;
  return `${minutes}:${String(rest).padStart(2, '0')}`;
}

export function formatMods(mods: readonly Mod[] | undefined): string {
  if (!mods || mods.length === 0) return 'NM';
  return mods.map((mod) => mod.acronym).join('');
}

const STATUS_LABELS: Record<number, string> = {
  [-2]: 'Graveyard',
  [-1]: 'WIP',
  0: 'Pending',
  1: 'Ranked',
  2: 'Approved',
  3: 'Qualified',
  4: 'Loved',
};

export function beatmapStatusLabel(status: number): string {
  return STATUS_LABELS[status] ?? 'Unknown';
}

const RULESET_LABELS: Record<Ruleset, string> = {
  osu: 'osu!',
  taiko: 'osu!taiko',
  fruits: 'osu!catch',
  mania: 'osu!mania',
};

export function rulesetLabel(ruleset: Ruleset): string {
  return RULESET_LABELS[ruleset];
}

const VARIANT_LABELS: Record<RulesetVariant, string> = {
  vanilla: 'Vanilla',
  relax: 'Relax',
  autopilot: 'Autopilot',
};

export function variantLabel(variant: RulesetVariant): string {
  return VARIANT_LABELS[variant];
}

const dateFormat = new Intl.DateTimeFormat('en-US', { dateStyle: 'medium' });
const dateTimeFormat = new Intl.DateTimeFormat('en-US', {
  dateStyle: 'medium',
  timeStyle: 'short',
});

export function formatDate(iso: string | null | undefined): string {
  if (!iso) return MISSING;
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? MISSING : dateFormat.format(date);
}

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return MISSING;
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? MISSING : dateTimeFormat.format(date);
}

export function formatStars(stars: number): string {
  return Number.isFinite(stars) ? `${twoDecimals.format(stars)}★` : MISSING;
}

export function formatRank(rank: number | null | undefined): string {
  return rank === null || rank === undefined ? MISSING : `#${integer.format(rank)}`;
}
