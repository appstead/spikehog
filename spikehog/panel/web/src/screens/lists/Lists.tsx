import { Ban, Check, FileText, Plus, RefreshCw, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getLists, refreshLists } from '../../api/lists';
import type { ListGroup, Lists as ListsData } from '../../api/lists';
import { listRules, removeRule, setRule } from '../../api/rules';
import type { Rule, RuleAction } from '../../api/rules';
import { ago, num, shortDate } from '../../lib/format';
import { groupDescription, groupTitle, threatsGroup } from '../../lib/groups';
import { plural } from '../../lib/plural';
import { useInFlight } from '../../lib/useInFlight';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { changeText, ruleErrorText } from '../../ui/ruleActions';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';

/** While a refresh runs (or a rule is being applied) the screen asks this often. */
const busyPollMs = 3000;

export function Lists() {
  return (
    <>
      <PageHeader title="Списки" subtitle="Що блокує spikehog, і ваші власні правила" />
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
          <h2>Підключені блоклисти</h2>
          <p>{state.kind === 'ok' ? summary(state.data) : 'Списки з config.yml'}</p>
        </div>
        <button type="button" class="button button-secondary button-small" disabled={running || starting} onClick={() => void refresh()}>
          <RefreshCw size={14} aria-hidden="true" class={running ? 'spin' : undefined} />
          {running ? 'Оновлюється…' : 'Оновити зараз'}
        </button>
      </div>
      {state.kind === 'loading' && <Skeleton height={200} />}
      {state.kind === 'error' && <LoadError text={errorText(state.error)} onRetry={reload} />}
      {state.kind === 'ok' && (
        <>
          {state.data.refresh.failed && !running && (
            <Alert tone="error">
              Не всі списки вдалося завантажити. spikehog далі блокує за останньою збереженою копією; наступна спроба — за
              розкладом.
            </Alert>
          )}
          <ul class="group-list">
            {state.data.groups.map((g) => (
              <GroupRow key={g.name} group={g} />
            ))}
          </ul>
          <p class="footnote">
            Додати чи вимкнути список можна в config.yml на сервері — у панелі це з’явиться згодом.
          </p>
        </>
      )}
    </section>
  );
}

function summary(l: ListsData): string {
  const total = l.groups.reduce((n, g) => n + (g.entries ?? 0), 0);
  const parts = [`${num(total)} ${plural(total, 'домен', 'домени', 'доменів')}`];
  if (l.refresh.running) {
    parts.push('оновлюється');
  } else if (l.refresh.finishedAt !== null) {
    parts.push(`оновлено ${ago(l.refresh.finishedAt, Date.now())}`);
  } else if (l.refreshPeriodSec > 0) {
    parts.push(`оновлюються кожні ${num(Math.round(l.refreshPeriodSec / 3600))} год`);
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
          {g.everyone ? <Badge tone="brand">Усі пристрої</Badge> : g.kids ? <Badge tone="warning">Дитячий профіль</Badge> : <Badge tone="neutral">Не використовується</Badge>}
        </div>
        {groupDescription(g.name) !== null && <p class="muted">{groupDescription(g.name)}</p>}
        <p class="group-meta">
          <strong>{g.entries === null ? 'кількість невідома' : `${num(g.entries)} ${plural(g.entries, 'домен', 'домени', 'доменів')}`}</strong>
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

/** A list source as a short line: host/…/file for URLs, the path for files, "правила в config" for inline rules. */
function sourceLabel(s: string): string {
  if (s.includes('\n')) {
    return 'правила в config.yml';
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
          label: 'Скасувати',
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
          label: 'Повернути',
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
          <h2>Мої правила</h2>
          <p>{applying ? 'Застосовується…' : 'Мають перевагу над усіма списками'}</p>
        </div>
      </div>
      <Segmented
        label="Правила"
        value={tab}
        options={[
          { value: 'allow', label: 'Завжди дозволені', count: state.kind === 'ok' ? count('allow') : null },
          { value: 'block', label: 'Завжди заблоковані', count: state.kind === 'ok' ? count('block') : null },
        ]}
        onChange={(t) => {
          setTab(t);
          setProblem(null);
        }}
      />
      <form class="rule-form" onSubmit={(e) => void add(e)}>
        <label class={problem === null ? 'input' : 'input input-invalid'}>
          <span class="sr-only">{tab === 'allow' ? 'Домен, який завжди дозволено' : 'Домен, який завжди заблоковано'}</span>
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
          Додати
        </button>
      </form>
      {problem !== null ? (
        <Alert tone="error" id="rule-problem">
          {problem}
        </Alert>
      ) : (
        <Alert tone="info" id="rule-hint">
          <span class="mono">example.com</span> — лише сам домен. <span class="mono">*.example.com</span> — домен разом із
          усіма піддоменами.
        </Alert>
      )}
      {state.kind === 'loading' && <Skeleton height={120} />}
      {state.kind === 'error' && <LoadError text={errorText(state.error)} onRetry={reload} />}
      {state.kind === 'ok' && shown.length === 0 && (
        <p class="empty-note">
          {tab === 'allow'
            ? 'Тут будуть домени, які ви дозволили — з журналу одним натиском або вручну.'
            : 'Тут будуть домени, які ви заблокували для всієї мережі.'}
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
                    ? `З файлу config/${r.action === 'allow' ? 'allowlist' : 'denylist'}.txt`
                    : r.addedAt === null
                      ? 'Додано в панелі'
                      : `Додано ${shortDate(r.addedAt)}`}
                </span>
              </span>
              {r.source === 'file' ? (
                <span class="row-icon" title="Змінюється у файлі на сервері" aria-label="Лише для читання">
                  <FileText size={16} />
                </span>
              ) : (
                <button
                  type="button"
                  class="icon-button"
                  aria-label={`Видалити ${r.domain}`}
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
