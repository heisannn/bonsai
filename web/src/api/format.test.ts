import { describe, expect, test } from 'vitest';
import {
  beatmapStatusLabel,
  formatAccuracy,
  formatLength,
  formatMods,
  formatPlayTime,
  formatPP,
  formatScore,
  rulesetLabel,
  variantLabel,
} from './format';

describe('formatPP', () => {
  test('rounds and groups thousands', () => {
    expect(formatPP(12345.6)).toBe('12,346pp');
    expect(formatPP(0)).toBe('0pp');
  });

  test('shows a dash when pp is missing', () => {
    expect(formatPP(null)).toBe('—');
    expect(formatPP(undefined)).toBe('—');
  });
});

describe('formatAccuracy', () => {
  test('formats a 0–100 percentage', () => {
    expect(formatAccuracy(98.7654)).toBe('98.77%');
    expect(formatAccuracy(100)).toBe('100.00%');
  });

  test('formats a 0–1 ratio', () => {
    expect(formatAccuracy(0.9512, 'ratio')).toBe('95.12%');
  });
});

describe('formatScore', () => {
  test('groups digits', () => {
    expect(formatScore(1234567890)).toBe('1,234,567,890');
    expect(formatScore(0)).toBe('0');
  });
});

describe('formatPlayTime', () => {
  test('breaks seconds into days, hours and minutes', () => {
    expect(formatPlayTime(0)).toBe('0m');
    expect(formatPlayTime(59)).toBe('0m');
    expect(formatPlayTime(3_660)).toBe('1h 1m');
    expect(formatPlayTime(90_061)).toBe('1d 1h 1m');
    expect(formatPlayTime(86_400)).toBe('1d 0h 0m');
  });
});

describe('formatLength', () => {
  test('formats minutes and padded seconds', () => {
    expect(formatLength(0)).toBe('0:00');
    expect(formatLength(65)).toBe('1:05');
    expect(formatLength(600)).toBe('10:00');
  });
});

describe('formatMods', () => {
  test('joins acronyms', () => {
    expect(formatMods([{ acronym: 'HD' }, { acronym: 'DT' }])).toBe('HDDT');
  });

  test('shows NM without mods', () => {
    expect(formatMods([])).toBe('NM');
    expect(formatMods(undefined)).toBe('NM');
  });
});

describe('labels', () => {
  test('beatmapStatusLabel maps every osu!api status', () => {
    expect(
      [-2, -1, 0, 1, 2, 3, 4].map((status) => beatmapStatusLabel(status)),
    ).toEqual([
      'Graveyard',
      'WIP',
      'Pending',
      'Ranked',
      'Approved',
      'Qualified',
      'Loved',
    ]);
    expect(beatmapStatusLabel(99)).toBe('Unknown');
  });

  test('rulesetLabel', () => {
    expect(rulesetLabel('osu')).toBe('osu!');
    expect(rulesetLabel('taiko')).toBe('osu!taiko');
    expect(rulesetLabel('fruits')).toBe('osu!catch');
    expect(rulesetLabel('mania')).toBe('osu!mania');
  });

  test('variantLabel', () => {
    expect(variantLabel('vanilla')).toBe('Vanilla');
    expect(variantLabel('relax')).toBe('Relax');
    expect(variantLabel('autopilot')).toBe('Autopilot');
  });
});
