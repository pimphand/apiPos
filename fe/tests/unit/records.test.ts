import { describe, expect, it } from 'vitest';
import { recordsWithId } from '@/lib/records';

describe('recordsWithId', () => {
  it('drops empty API entries before templates read their id', () => {
    expect(recordsWithId([{ id: 'employee-1' }, null, undefined, {}, { id: '' }])).toEqual([{ id: 'employee-1' }]);
  });

  it('returns an empty list for a missing or malformed response', () => {
    expect(recordsWithId(undefined)).toEqual([]);
    expect(recordsWithId({ employees: [] })).toEqual([]);
  });
});
