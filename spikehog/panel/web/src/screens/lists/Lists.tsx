import { Ban, Check, FileText, Plus, RefreshCw, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getLists, refreshLists } from '../../api/lists';
import type { ListGroup, Lists as ListsData } from '../../api/lists';
import { listRules, removeRule, setRule } from '../../api/rules';
import type { Rule, RuleAction } from '../../api/rules';
import { t, tRich } from '../../i18n';
import { ago, num, shortDate } from '../../lib/format';
import { groupDescription, groupTitle, threatsGroup } from '../../lib/groups';
import { useInFlight } from '../../lib/useInFlight';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { changeText, ruleErrorText } from '../../ui/ruleActions';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';
import { SiteCheckCard } from './SiteCheck';

/** While a refresh runs (or a rule is being applied) the screen asks this often. */
const busyPollMs = 3000;

export function Lists() {
  return (
    <>
      <PageHeader title={t('lists.title')} subtitle={t('lists.subtitle')} />
      <SiteCheckCard />
      <div class="lists-grid">
        <Blocklists />
        <MyRules />
      </div>
    </>
  );
}

function Blocklists() {
  const [state, reload] = useLoad(getLists);
  const [starting, setStarting] = useState(false);
  const running = state.kind === 'ok' && state.data.refresh.running;

  useEffect(() => {
    if (!running) {
      return undefined;
    }
    const timer = setInterval(reload, busyPollMs);

    return () => {
      clearInterval(timer);
    };
  }, [running, reload]);

  const refresh = async () => {
    setStarting(true);
    try {
      await refreshLists();
      reload();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setStarting(false);
    }
  };

  return (
    <section class="card panel-card">
      <div class="card-head">
        <div>
          <h2>{t('lists.blocklists')}</h2>
          <p>{state.kind === 'ok' ? summary(state.data) : t('lists.fromConfig')}</p>
        </div>
        <button type="button" class="button button-secondary button-small" disabled={running || starting} onClick={() => void refresh()}>
          <RefreshCw size={14} aria-hidden="true" class={running ? 'spin' : undefined} />
          {running ? t('lists.refreshing') : t('lists.refresh')}
        </button>
      </div>
      {state.kind === 'loading' && <Skeleton height={200} />}
      {state.kind === 'error' && <LoadError text={errorText(state.error)} onRetry={reload} />}
      {state.kind === 'ok' && (
        <>
          {state.data.refresh.failed && !running && (
            <Alert tone="error">{t('lists.failed')}</Alert>
          )}
          <ul class="group-list">
            {state.data.groups.map((g) => (
              <GroupRow key={g.name} group={g} />
            ))}
          </ul>
          <p class="footnote">{t('lists.addInConfig')}</p>
        </>
      )}
    </section>
  );
}

function summary(l: ListsData): string {
  const total = l.groups.reduce((n, g) => n + (g.entries ?? 0), 0);
  const parts = [t('lists.domains', { count: total, n: num(total) })];
  if (l.refresh.running) {
    parts.push(t('lists.updating'));
  } else if (l.refresh.finishedAt !== null) {
    parts.push(t('lists.updated', { ago: ago(l.refresh.finishedAt, Date.now()) }));
  } else if (l.refreshPeriodSec > 0) {
    parts.push(t('lists.period', { hours: num(Math.round(l.refreshPeriodSec / 3600)) }));
  }

  return parts.join(' · ');
}

function GroupRow({ group: g }: { readonly group: ListGroup }) {
  const threat = g.name === threatsGroup;

  return (
    <li class="group-row">
      <span class={threat ? 'row-icon row-icon-lg row-icon-warning' : 'row-icon row-icon-lg row-icon-blocked'} aria-hidden="true">
        {threat ? <ShieldAlert size={18} /> : <ShieldCheck size={18} />}
      </span>
      <div class="group-main">
        <div class="group-title">
          <strong>{groupTitle(g.name)}</strong>
          {g.everyone ? (
            <Badge tone="brand">{t('lists.everyone')}</Badge>
          ) : g.kids ? (
            <Badge tone="warning">{t('lists.kids')}</Badge>
          ) : (
            <Badge tone="neutral">{t('lists.unused')}</Badge>
          )}
        </div>
        {groupDescription(g.name) !== null && <p class="muted">{groupDescription(g.name)}</p>}
        <p class="group-meta">
          <strong>{g.entries === null ? t('lists.unknownCount') : t('lists.domains', { count: g.entries, n: num(g.entries) })}</strong>
          {g.sources.map((s) => (
            <span key={s} class="mono muted source" title={s}>
              {sourceLabel(s)}
            </span>
          ))}
        </p>
      </div>
    </li>
  );
}

/** A list source as a short line: host/…/file for URLs, the path for files, "rules in config.yml" for inline rules. */
function sourceLabel(s: string): string {
  if (s.includes('\n')) {
    return t('lists.inlineRules');
  }
  try {
    const u = new URL(s);
    const parts = u.pathname.split('/').filter(Boolean);
    const file = parts.at(-1) ?? '';

    return parts.length > 1 ? `${u.host}/…/${file}` : `${u.host}/${file}`;
  } catch {
    return s;
  }
}

function MyRules() {
  const [tab, setTab] = useState<RuleAction>('allow');
  const [state, reload] = useLoad(listRules);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const removing = useInFlight();
  const applying = state.kind === 'ok' && state.data.applying;

  useEffect(() => {
    if (!applying) {
      return undefined;
    }
    const timer = setInterval(reload, busyPollMs);

    return () => {
      clearInterval(timer);
    };
  }, [applying, reload]);

  const rules = state.kind === 'ok' ? state.data.rules : [];
  const count = (a: RuleAction) => rules.filter((r) => r.action === a).length;
  const shown = rules.filter((r) => r.action === tab);

  const add = async (ev: Event) => {
    ev.preventDefault();
    const domain = input.trim();
    if (domain === '' || busy) {
      return;
    }
    setBusy(true);
    setProblem(null);
    try {
      const change = await setRule(domain, tab);
      setInput('');
      reload();
      showToast({
        tone: 'success',
        text: changeText(change, tab),
        action: {
          label: t('lists.undo'),
          run: () => {
            const back = change.replaced === null ? removeRule(domain, tab) : setRule(domain, change.replaced);
            back.then(reload, (err: unknown) => {
              showToast({ tone: 'error', text: errorText(err) });
            });
          },
        },
      });
    } catch (err) {
      setProblem(ruleErrorText(err));
    } finally {
      setBusy(false);
    }
  };

  const ruleKey = (r: Rule) => `${r.action}:${r.domain}`;

  const remove = async (r: Rule) => {
    try {
      const change = await removeRule(r.domain, r.action);
      reload();
      showToast({
        tone: 'success',
        text: changeText(change, r.action === 'block' ? 'allow' : 'block'),
        action: {
          label: t('lists.restore'),
          run: () => {
            setRule(r.domain, r.action).then(reload, (err: unknown) => {
              showToast({ tone: 'error', text: errorText(err) });
            });
          },
        },
      });
    } catch (err) {
      // removed already, from another tab or an assistant: the list just catches up
      if (err instanceof ApiError && err.code === 'rule_not_found') {
        reload();

        return;
      }
      showToast({ tone: 'error', text: ruleErrorText(err) });
    }
  };

  return (
    <section class="card panel-card">
      <div class="card-head">
        <div>
          <h2>{t('lists.myRules')}</h2>
          <p>{applying ? t('lists.applying') : t('lists.myRulesText')}</p>
        </div>
      </div>
      <Segmented
        label={t('lists.rules')}
        value={tab}
        options={[
          { value: 'allow', label: t('lists.alwaysAllowed'), count: state.kind === 'ok' ? count('allow') : null },
          { value: 'block', label: t('lists.alwaysBlocked'), count: state.kind === 'ok' ? count('block') : null },
        ]}
        onChange={(t) => {
          setTab(t);
          setProblem(null);
        }}
      />
      <form class="rule-form" onSubmit={(e) => void add(e)}>
        <label class={problem === null ? 'input' : 'input input-invalid'}>
          <span class="sr-only">{tab === 'allow' ? t('lists.allowInput') : t('lists.blockInput')}</span>
          <input
            class="mono"
            placeholder="*.example.com"
            value={input}
            maxLength={253}
            autoCapitalize="off"
            spellcheck={false}
            aria-invalid={problem !== null}
            aria-describedby={problem === null ? 'rule-hint' : 'rule-problem'}
            onInput={(e) => {
              setInput(e.currentTarget.value);
            }}
          />
        </label>
        <button type="submit" class="button button-primary" disabled={busy || input.trim() === ''}>
          <Plus size={16} aria-hidden="true" />
          {t('lists.add')}
        </button>
      </form>
      {problem !== null ? (
        <Alert tone="error" id="rule-problem">
          {problem}
        </Alert>
      ) : (
        <Alert tone="info" id="rule-hint">
          {tRich('lists.syntax', { exact: <span class="mono">example.com</span>, wildcard: <span class="mono">*.example.com</span> })}
        </Alert>
      )}
      {state.kind === 'loading' && <Skeleton height={120} />}
      {state.kind === 'error' && <LoadError text={errorText(state.error)} onRetry={reload} />}
      {state.kind === 'ok' && shown.length === 0 && (
        <p class="empty-note">
          {tab === 'allow'
            ? t('lists.emptyAllow')
            : t('lists.emptyBlock')}
        </p>
      )}
      {shown.length > 0 && (
        <ul class="rule-list">
          {shown.map((r) => (
            <li key={`${r.action}:${r.domain}`} class="rule-row">
              <span class={r.action === 'allow' ? 'row-icon row-icon-allowed' : 'row-icon row-icon-blocked'} aria-hidden="true">
                {r.action === 'allow' ? <Check size={16} /> : <Ban size={16} />}
              </span>
              <span class="mini-main">
                <strong class="mono">{r.domain}</strong>
                <span class="muted">
                  {r.source === 'file'
                    ? t('lists.fromFile', { file: r.action === 'allow' ? 'allowlist' : 'denylist' })
                    : r.addedAt === null
                      ? t('lists.addedInPanel')
                      : t('lists.addedOn', { date: shortDate(r.addedAt) })}
                </span>
              </span>
              {r.source === 'file' ? (
                <span class="row-icon" title={t('lists.inFile')} aria-label={t('lists.readOnly')}>
                  <FileText size={16} />
                </span>
              ) : (
                <button
                  type="button"
                  class="icon-button"
                  aria-label={t('lists.remove', { domain: r.domain })}
                  disabled={removing.has(ruleKey(r))}
                  onClick={() => void removing.run(ruleKey(r), () => remove(r))}
                >
                  <Trash2 size={16} />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
