import { describe, expect, it } from 'vitest';

import { parseEntry } from '../api/queries';
import { allowedEntry, blockedEntry } from '../test/fixtures';
import { outcome, outcomeLabel } from './groups';

const label = (over: Record<string, unknown>) => outcomeLabel(outcome(parseEntry({ ...blockedEntry, ...over })));

describe('outcome', () => {
  it('names the list that blocked a query', () => {
    expect(label({})).toBe('Заблоковано · Реклама');
  });

  it('calls a block by the threats group a threat, whatever else matched', () => {
    expect(label({ blockedBy: [{ list: 'ads', rule: 'x' }, { list: 'threats', rule: 'x' }] })).toBe('Загроза');
  });

  it('tells cached, safe search and plain answers apart', () => {
    expect(outcomeLabel(outcome(parseEntry(allowedEntry)))).toBe('З кешу');
    expect(label({ status: 'allowed', responseType: 'RESOLVED', reason: 'SAFESEARCH (forcesafesearch.google.com)', blockedBy: null })).toBe('Безпечний пошук');
    expect(label({ status: 'allowed', responseType: 'RESOLVED', reason: 'RESOLVED (upstream)', blockedBy: null })).toBe('Дозволено');
  });
});
