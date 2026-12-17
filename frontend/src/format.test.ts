import { describe, expect, it } from 'vitest';

import { baseName, formatSize, formatTime } from './format';

describe('formatSize', () => {
  it('formats zero and units', () => {
    expect(formatSize(0)).toBe('0 B');
    expect(formatSize(1536)).toBe('1.5 KB');
  });
});

describe('baseName', () => {
  it('handles both separators', () => {
    expect(baseName('C:\\a\\b.txt')).toBe('b.txt');
    expect(baseName('/a/b c.txt')).toBe('b c.txt');
  });
});

describe('formatTime', () => {
  it('formats local time with weekday', () => {
    expect(formatTime(new Date(2026, 11, 17, 5, 4, 3).toISOString())).toBe('12-17-2026 05:04:03 (Thu)');
  });
});
