import { Component, DestroyRef, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api } from '../core/api';
import { Connections, Outside, ProxyKind } from '../core/connection';
import { I18n } from '../core/i18n';
import { Choices, Option } from './choices';
import { Copy } from './copy';
import { Info } from './info';

/** What is still to be done so the server can be reached from outside, and whether it can. */
@Component({
  selector: 'py-way-state',
  imports: [Choices, Copy, FormsModule, Info],
  template: `
    @let t = i18n.t().connect;
    @if (connections.now(); as c) {
      @if (c.way === 'cloudflare' || c.way === 'tailscale') {
        <p class="state" [attr.data-state]="c.state.state === 'on' ? 'open' : c.state.state === 'problem' ? 'locked' : 'expired'" role="status">{{ t.states[c.state.state] }}</p>
        @switch (c.state.state) {
          @case ('problem') {
            <p class="note" data-tone="error">{{ t.problem }}@if (c.state.detail) {<br /><span class="mono">{{ c.state.detail }}</span>}</p>
          }
          @case ('login') {
            <p>{{ t.login }}</p>
            @if (c.state.login) {<a class="btn btn-primary" [href]="c.state.login" target="_blank" rel="noopener">{{ t.loginOpen }}</a>}
          }
          @case ('approve') {
            <p>{{ t.approve }}</p>
            <a class="btn btn-primary" href="https://login.tailscale.com/admin/machines" target="_blank" rel="noopener">{{ t.approveOpen }}</a>
          }
          @case ('locked') {
            <p>{{ t.locked }}</p>
            @if (c.state.detail) {<div class="code"><code>{{ c.state.detail }}</code><py-copy [text]="c.state.detail" /></div>}
          }
          @case ('https') {
            <p>{{ t.https }}</p>
            @if (c.state.login) {<a class="btn btn-primary" [href]="c.state.login" target="_blank" rel="noopener">{{ t.turnOn }}</a>} @else {<p class="hint">{{ t.byHand }}</p>}
          }
          @case ('funnel') {
            <p>{{ t.funnel }}</p>
            @if (c.state.login) {<a class="btn btn-primary" [href]="c.state.login" target="_blank" rel="noopener">{{ t.turnOn }}</a>} @else {<p class="hint">{{ t.byHand }}</p>}
          }
        }
      }
      @if (c.way === 'proxy') {
        <details [open]="open()">
          <summary>{{ t.template }}</summary>
          <p class="soft">{{ t.templateText }}</p>
          <py-choices [grid]="true" [label]="i18n.t().welcome.proxyKind" [options]="kinds" [(value)]="kind" />
          <label class="field"><span class="label">{{ t.target }}<py-info tip="target" /></span><input class="input mono" name="target" autocomplete="off" spellcheck="false" [ngModel]="target()" (change)="target.set($any($event.target).value.trim())" /><span class="hint">{{ t.targetText }}</span></label>
          <div class="template"><pre tabindex="0">{{ template() }}</pre><py-copy [label]="t.copyTemplate" [text]="template()" /></div>
        </details>
      }
      @if (reachable()) {
        <div class="outside">
          <button type="button" class="btn btn-outline" [disabled]="looking()" (click)="look()">{{ looking() ? t.looking : t.outside }}</button>
          <ul role="status">
            @if (again()) {
              <li><span class="state" data-state="expired"></span>{{ t.waiting }}</li>
            } @else if (outside(); as o) {
              @if (o.to) {<li><span class="state" data-state="locked"></span>{{ t.redirect(o.to) }}</li>}
              @if (o.share !== 'none' && o.share !== 'redirect') {<li><span class="state" [attr.data-state]="o.share === 'ok' ? 'open' : 'locked'"></span>{{ t.outsideShare[o.share] }}</li>}
              @if (o.admin !== 'none' && o.admin !== 'redirect') {<li><span class="state" [attr.data-state]="o.admin === 'closed' ? 'open' : o.admin === 'open' && c.guard === 'nothing' ? 'expired' : 'locked'"></span>{{ o.admin === 'open' && c.guard !== 'nothing' ? t.openBad : t.outsideAdmin[o.admin] }}</li>}
            }
          </ul>
        </div>
      }
    }
  `,
  styles: `
    :host { display: grid; gap: 14px; justify-items: start; font-size: 14px; line-height: 1.5; }
    :host > * { max-width: 100%; }
    .code, details, .outside { width: 100%; }
    summary { font-weight: 600; cursor: pointer; }
    details > * + * { margin-top: 14px; }
    details > p { margin-top: 6px; }
    .template { position: relative; border: 1px solid var(--rule); border-radius: var(--r-ui); background: var(--bg-3); py-copy { position: absolute; top: 6px; right: 6px; background: var(--bg-3); border-radius: var(--r-ui); } }
    pre { max-height: 340px; overflow: auto; padding: 14px 44px 14px 14px; font: 12px/1.6 var(--font-mono); white-space: pre; }
    ul:has(li) { display: grid; gap: 8px; margin-top: 14px; }
    li { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 10px; .state { gap: 0; } }
  `,
})
export class WayState {
  /** Shows the template at once. */
  readonly open = input(false);
  protected readonly i18n = inject(I18n);
  protected readonly connections = inject(Connections);
  protected readonly kinds: Option[] = [{ id: 'caddy', title: 'Caddy' }, { id: 'nginx', title: 'nginx' }, { id: 'traefik', title: 'Traefik' }];
  protected readonly kind = signal<string>(this.connections.now()?.proxyKind || 'caddy');
  protected readonly target = signal('127.0.0.1:8081');
  protected readonly template = signal('');
  protected readonly outside = signal<Outside | null>(null);
  protected readonly looking = signal(false);
  /** How often it still looks by itself: a new address takes a while until everybody knows it. */
  protected readonly again = signal(0);
  protected readonly reachable = computed(() => {
    const c = this.connections.now();
    return !!c && c.way !== 'home' && (c.way === 'proxy' || c.state.state === 'on');
  });
  private timer?: ReturnType<typeof setTimeout>;
  private readonly way = computed(() => this.connections.now()?.way);
  private readonly api = inject(Api);

  constructor() {
    // The secret and the names in it may be new after a change.
    effect(() => {
      const [kind, target] = [this.kind() as ProxyKind, this.target()];
      if (this.way() !== 'proxy' || !this.connections.now()?.run) return;
      this.api.get<{ text: string }>(`/connection/template/${kind}?target=${encodeURIComponent(target)}`).then(({ text }) => this.template.set(text), () => this.template.set(''));
    });
    // As soon as the connection is there, look what others see.
    effect(() => {
      if (this.reachable() && this.way() !== 'proxy') untracked(() => void this.look(this.open() ? 12 : 0));
    });
    const timer = setInterval(() => {
      const c = this.connections.now();
      if (c && (c.way === 'cloudflare' || c.way === 'tailscale') && (c.state.state !== 'on') && !document.hidden) this.connections.load().catch(() => {});
    }, 2000);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(timer);
      clearTimeout(this.timer);
    });
  }

  protected async look(again = 0): Promise<void> {
    if (this.looking()) return;
    clearTimeout(this.timer);
    this.looking.set(true);
    this.outside.set(null);
    try {
      const o = await this.api.post<Outside>('/connection/outside');
      this.outside.set(o);
      this.again.set(again && (o.share === 'unreachable' || o.admin === 'unreachable') ? again - 1 : 0);
      if (this.again()) this.timer = setTimeout(() => void this.look(this.again()), 8000);
    } catch {
      this.outside.set({ share: 'unreachable', admin: 'none' });
      this.again.set(0);
    } finally {
      this.looking.set(false);
    }
  }
}
