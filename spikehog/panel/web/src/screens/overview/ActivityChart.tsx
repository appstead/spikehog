import { useState } from 'preact/hooks';

import type { HourPoint } from '../../api/stats';
import { t } from '../../i18n';
import { compact, hourLabel, num } from '../../lib/format';

const hourMs = 3_600_000;
const slots = 24;

/** The last 24 hours ending with the current one; hours without queries are zeros. */
export function lastDay(points: readonly HourPoint[], now: number): HourPoint[] {
  const current = Math.floor(now / hourMs) * hourMs;
  const byHour = new Map(points.map((p) => [Math.floor(p.hour / hourMs) * hourMs, p]));

  return Array.from({ length: slots }, (_, i) => {
    const hour = current - (slots - 1 - i) * hourMs;

    return byHour.get(hour) ?? { hour, queries: 0, blocked: 0 };
  });
}

/** A round axis top at or above max: three gridline steps of 1, 2, 2.5, 4, 5 or 8 times a power of ten. */
export function niceMax(max: number): number {
  if (max <= 0) {
    return 3;
  }
  const step = max / 3;
  const pow = 10 ** Math.floor(Math.log10(step));
  const nice = [1, 2, 2.5, 4, 5, 8, 10].find((m) => m * pow >= step) ?? 10;

  return nice * pow * 3;
}

export type ActivityChartProps = { readonly points: readonly HourPoint[]; readonly now: number };

/** Queries per hour, allowed and blocked stacked; hover shows the hour's numbers. */
export function ActivityChart({ points, now }: ActivityChartProps) {
  const [hover, setHover] = useState<number | null>(null);
  const day = lastDay(points, now);
  const top = niceMax(Math.max(...day.map((p) => p.queries)));
  const shown = hover === null ? null : day[hover];

  return (
    <figure class="chart">
      <div class="chart-legend" aria-hidden="true">
        <span><i class="legend-swatch legend-allowed" />{t('chart.allowed')}</span>
        <span><i class="legend-swatch legend-blocked" />{t('chart.blocked')}</span>
      </div>
      <div class="chart-body">
        <div class="chart-y" aria-hidden="true">
          {[3, 2, 1, 0].map((k) => (
            <span key={k}>{compact((top / 3) * k)}</span>
          ))}
        </div>
        <div
          class="chart-plot"
          onMouseLeave={() => {
            setHover(null);
          }}
        >
          {[0, 1, 2, 3].map((k) => (
            <i key={k} class="chart-gridline" style={{ bottom: `${String((k / 3) * 100)}%` }} />
          ))}
          <div class="chart-bars" aria-hidden="true">
            {day.map((p, i) => {
              const allowed = p.queries - p.blocked;

              return (
                <div
                  key={p.hour}
                  class={i === hover ? 'chart-col chart-col-active' : 'chart-col'}
                  onMouseEnter={() => {
                    setHover(i);
                  }}
                >
                  {p.blocked > 0 && <div class="bar bar-blocked" style={{ height: `${String((p.blocked / top) * 100)}%` }} />}
                  {allowed > 0 && <div class="bar bar-allowed" style={{ height: `${String((allowed / top) * 100)}%` }} />}
                </div>
              );
            })}
          </div>
          {shown !== null && shown !== undefined && hover !== null && (
            <div
              class={hover > slots / 2 ? 'chart-tooltip chart-tooltip-left' : 'chart-tooltip'}
              style={{ left: `${String(((hover + 0.5) / slots) * 100)}%` }}
            >
              <strong>
                {hourLabel(shown.hour)} – {hourLabel(shown.hour + hourMs)}
              </strong>
              <span><i class="legend-swatch legend-allowed" />{t('chart.allowed')} <b>{num(shown.queries - shown.blocked)}</b></span>
              <span><i class="legend-swatch legend-blocked" />{t('chart.blocked')} <b>{num(shown.blocked)}</b></span>
            </div>
          )}
        </div>
      </div>
      <div class="chart-x" aria-hidden="true">
        {day.map((p, i) => (
          <span key={p.hour}>{i === slots - 1 ? t('chart.now') : i % 4 === 0 ? hourLabel(p.hour) : ''}</span>
        ))}
      </div>
      <table class="sr-only">
        <caption>{t('chart.caption')}</caption>
        <thead>
          <tr>
            <th scope="col">{t('chart.hour')}</th>
            <th scope="col">{t('chart.allowed')}</th>
            <th scope="col">{t('chart.blocked')}</th>
          </tr>
        </thead>
        <tbody>
          {day.map((p) => (
            <tr key={p.hour}>
              <th scope="row">{hourLabel(p.hour)}</th>
              <td>{p.queries - p.blocked}</td>
              <td>{p.blocked}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  );
}
