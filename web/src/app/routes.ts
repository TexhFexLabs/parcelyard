import { inject } from '@angular/core';
import { CanActivateFn, Router, Routes } from '@angular/router';
import { Session } from './core/session';

/** Sends everyone without a session to the sign-in page and back afterwards. */
const signedIn: CanActivateFn = async (_, state) => {
  const session = inject(Session);
  const router = inject(Router);
  if (await session.check()) return !session.fresh() || state.url.startsWith('/admin/welcome') || router.createUrlTree(['/admin/welcome']);
  return router.createUrlTree(['/admin/sign-in'], { queryParams: state.url === '/admin' ? {} : { next: state.url } });
};

/** Pages that only make sense with the right role. The server refuses the data behind them anyway. */
const only = (who: 'admin' | 'mayChange'): CanActivateFn => () => inject(Session)[who]() || inject(Router).createUrlTree(['/admin/files']);

/** For a page outside of the shell. Guards of one route run at the same time, so one has to ask both questions. */
const owner: CanActivateFn = async (route, state) => {
  const [session, router] = [inject(Session), inject(Router)];
  if (!(await session.check())) return router.createUrlTree(['/admin/sign-in'], { queryParams: { next: state.url } });
  return session.admin() || router.createUrlTree(['/admin/files']);
};

export const routes: Routes = [
  { path: '', pathMatch: 'full', loadComponent: () => import('./pages/home').then((m) => m.Home) },
  { path: 's/:slug', loadComponent: () => import('./pages/public-share').then((m) => m.PublicShare) },
  { path: 'device/:token', loadComponent: () => import('./pages/device').then((m) => m.DevicePage) },
  { path: 'admin/sign-in', loadComponent: () => import('./pages/sign-in').then((m) => m.SignIn) },
  { path: 'admin/setup', loadComponent: () => import('./pages/setup').then((m) => m.Setup) },
  { path: 'admin/invite', loadComponent: () => import('./pages/invitation').then((m) => m.Invitation) },
  { path: 'admin/welcome', canActivate: [owner], loadComponent: () => import('./pages/welcome').then((m) => m.Welcome) },
  {
    path: 'admin',
    canActivate: [signedIn],
    loadComponent: () => import('./pages/shell').then((m) => m.Shell),
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'files' },
      { path: 'files', loadComponent: () => import('./pages/files').then((m) => m.Files) },
      { path: 'files/:folder', loadComponent: () => import('./pages/files').then((m) => m.Files) },
      { path: 'given', loadComponent: () => import('./pages/given').then((m) => m.GivenPage) },
      { path: 'trash', canActivate: [only('mayChange')], loadComponent: () => import('./pages/trash').then((m) => m.Trash) },
      { path: 'shares', canActivate: [only('mayChange')], loadComponent: () => import('./pages/shares').then((m) => m.Shares) },
      { path: 'shares/:id', canActivate: [only('mayChange')], loadComponent: () => import('./pages/share-edit').then((m) => m.ShareEdit) },
      { path: 'stats', canActivate: [only('mayChange')], loadComponent: () => import('./pages/stats').then((m) => m.Stats) },
      { path: 'storage', canActivate: [only('admin')], loadComponent: () => import('./pages/space').then((m) => m.SpacePage) },
      { path: 'accounts', canActivate: [only('admin')], loadComponent: () => import('./pages/users').then((m) => m.Users) },
      { path: 'devices', canActivate: [only('admin')], loadComponent: () => import('./pages/devices').then((m) => m.Devices) },
      { path: 'settings', loadComponent: () => import('./pages/settings').then((m) => m.Settings) },
    ],
  },
  { path: '**', loadComponent: () => import('./pages/home').then((m) => m.Home) },
];
