import { describe, expect, it } from 'vitest';

import { baseName, formatSize } from './format';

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
