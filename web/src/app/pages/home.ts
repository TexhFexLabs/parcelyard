import { Component, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { I18n } from '../core/i18n';
import { Mark } from '../ui/mark';
import { Prefs } from '../ui/prefs';
import { SystemStatus } from '../ui/system-status';

@Component({
  selector: 'py-home',
  imports: [Mark, Prefs, RouterLink, SystemStatus],
  template: `
    <div class="centre">
      <header><py-prefs /></header>
      <main>
        <py-mark [size]="44" />
        <h1>{{ i18n.t().home.title }}</h1>
        <p class="soft">{{ i18n.t().home.text }}</p>
        <py-system-status (manage)="manage.set($event)" />
      </main>
      <footer class="soft">@if (manage()) {<a routerLink="/admin">{{ i18n.t().home.manage }}</a>}</footer>
    </div>
  `,
  styles: `py-system-status { margin-top: 44px; } header { text-align: right; } py-mark { margin-bottom: 26px; } footer { font-size: 13px; } footer a { display: inline-block; padding: 10px 0; }`,
})
export class Home {
  protected readonly i18n = inject(I18n);
  protected readonly manage = signal(false);
}
