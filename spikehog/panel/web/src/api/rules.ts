import {
  asRecord, field, isBool, isString, listField, oneOf, optionalNumber, optionalTime, request,
} from './client';

export const ruleActions = ['allow', 'block'] as const;
export type RuleAction = (typeof ruleActions)[number];

export interface Rule {
  readonly domain: string;
  readonly action: RuleAction;
  /** panel: added here; file: config/allowlist.txt or denylist.txt, read-only. */
  readonly source: 'panel' | 'file';
  readonly addedAt: number | null;
}

export interface RuleList {
  readonly rules: readonly Rule[];
  /** Blocky does not use the latest change yet. */
  readonly applying: boolean;
}

export interface RuleChange {
  readonly rule: Rule | null;
  /** The action the domain had before, for undo. */
  readonly replaced: RuleAction | null;
  readonly applied: boolean;
  /** How long devices may still use the answer from before; null when unknown. */
  readonly devicesMayCacheSec: number | null;
}

const isAction = oneOf(ruleActions);

export function parseRule(v: unknown): Rule {
  const o = asRecord(v);

  return {
    domain: field(o, 'domain', isString),
    action: field(o, 'action', isAction),
    source: field(o, 'source', oneOf(['panel', 'file'] as const)),
    addedAt: optionalTime(o, 'addedAt'),
  };
}

function parseChange(v: unknown): RuleChange {
  const o = asRecord(v);
  const replaced = o.replaced;

  return {
    rule: o.rule === undefined || o.rule === null ? null : parseRule(o.rule),
    replaced: replaced === undefined || replaced === null || replaced === '' ? null : field(o, 'replaced', isAction),
    applied: field(o, 'applied', isBool),
    devicesMayCacheSec: optionalNumber(o, 'devicesMayCacheSec'),
  };
}

export async function listRules(): Promise<RuleList> {
  const o = asRecord(await request('GET', '/api/rules'));

  return { rules: listField(o, 'rules', parseRule), applying: field(o, 'applying', isBool) };
}

export async function setRule(domain: string, action: RuleAction): Promise<RuleChange> {
  return parseChange(await request('POST', '/api/rules', { domain, action }));
}

export async function removeRule(domain: string, action: RuleAction): Promise<RuleChange> {
  return parseChange(await request('DELETE', '/api/rules', { domain, action }));
}
