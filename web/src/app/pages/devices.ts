import { Component, inject } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Connections } from '../core/connection';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Loading } from '../ui/loading';
import { DeviceList } from './device-list';
import { Info } from '../ui/info';

@Component({
  selector: 'py-devices',
  imports: [DeviceList, Info, Loading, RouterLink],
  template: `
    @let t = i18n.t().devices;
    <div class="page-head"><div><h1>{{ t.title }}<py-info tip="devices" /></h1><p class="soft">{{ t.text }}</p></div></div>
    @if (connections.now(); as c) {
      @if (c.guard === 'devices' && (c.way === 'proxy' || c.way === 'cloudflare')) {
        <py-device-list />
      } @else {
        <section class="box empty"><p>{{ t.notNeeded }}</p><a class="btn btn-outline" routerLink="/admin/welcome">{{ t.toSettings }}</a></section>
      }
    } @else {
      <section class="box"><py-loading /></section>
    }
  `,
  styles: `:host { display: block; max-width: 960px; } .page-head p { max-width: 62ch; margin-top: 6px; }`,
})
export class Devices {
  protected readonly i18n = inject(I18n);
  protected readonly connections = inject(Connections);

  constructor() {
    const toasts = inject(Toasts);
    this.connections.load().catch((err) => toasts.fail(err));
  }
}
