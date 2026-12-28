import { Component, computed, input } from '@angular/core';

/** One set of outline icons, 24 units wide, drawn for this project. */
const PATHS = {
  folder: 'M3 6.5h6l2 2.5h10v10H3z',
  file: 'M6 3h8l4 4v14H6zM14 3v4h4',
  image: 'M4 4h16v16H4zM4 16l5-5 4 4 3-3 4 4M15 8.5h.01',
  video: 'M4 5h16v14H4zM10 9l5 3-5 3z',
  audio: 'M9 18V6l10-2v12M9 18a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0zM19 16a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0z',
  text: 'M6 3h12v18H6zM9 8h6M9 12h6M9 16h4',
  list: 'M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01',
  tiles: 'M4 4h6.5v6.5H4zM13.5 4H20v6.5h-6.5zM4 13.5h6.5V20H4zM13.5 13.5H20V20h-6.5z',
  inbox: 'M4 13l3-8h10l3 8v6H4zM4 13h5l1 2.5h4l1-2.5h5',
  filter: 'M4 7h16M7 12h10M10 17h4',
  tag: 'M4 4h7.5L20 12.5 12.5 20 4 11.5zM8 8h.01',
  info: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 11v5.5M12 7.8h.01',
  left: 'M15 6l-6 6 6 6',
  minus: 'M5 12h14',
  up: 'M12 19V5M6 11l6-6 6 6',
  down: 'M12 5v14M6 13l6 6 6-6',
  cloud: 'M7 18.5a4.5 4.5 0 0 1-.6-8.96A6 6 0 0 1 18 11a3.8 3.8 0 0 1-.5 7.5z',
  disk: 'M4 5h16v6H4zM4 13h16v6H4zM7.5 8h.01M7.5 16h.01',
  chart: 'M4 20h16M7 16v-5M12 16V5M17 16V9',
  gear: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 9.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM9 19.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z',
  link: 'M10 14a4 4 0 0 0 5.7 0l3.1-3.1a4 4 0 0 0-5.7-5.7L12 6.3M14 10a4 4 0 0 0-5.7 0l-3.1 3.1a4 4 0 0 0 5.7 5.7l1.1-1.1',
  edit: 'M4 20l1-4L16 5l3 3L8 19zM14 7l3 3',
  upload: 'M12 16V4M7 9l5-5 5 5M4 20h16',
  download: 'M12 4v12M7 11l5 5 5-5M4 20h16',
  plus: 'M12 5v14M5 12h14',
  trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5',
  close: 'M6 6l12 12M18 6L6 18',
  check: 'M5 12.5l4.5 4.5L19 7.5',
  copy: 'M9 9h11v11H9zM15 9V4H4v11h5',
  more: 'M12 5.5h.01M12 12h.01M12 18.5h.01',
  search: 'M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM16 16l4.5 4.5',
  sun: 'M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4',
  moon: 'M20 14.5A8.5 8.5 0 0 1 9.5 4 8.5 8.5 0 1 0 20 14.5z',
  signout: 'M14 4H5v16h9M10 12h11M17 8l4 4-4 4',
  back: 'M12 4.5a8 8 0 1 1-7.7 5.8M12 4.5l3-2.6M12 4.5l3 2.6',
  ahead: 'M12 4.5a8 8 0 1 0 7.7 5.8M12 4.5L9 1.9M12 4.5L9 7.1',
  before: 'M18 6l-9 6 9 6zM6 6v12',
  after: 'M6 6l9 6-9 6zM18 6v12',
  halt: 'M7 5.5h3v13H7zM14 5.5h3v13h-3z',
  airplay: 'M7 17H4V5h16v12h-3M12 14.5l4.5 5.5h-9z',
  cast: 'M3 8.5V5h18v14h-7M3 12a7 7 0 0 1 7 7M3 15.7a3.3 3.3 0 0 1 3.3 3.3M3 19h.01',
  sound: 'M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM15.5 9a4.2 4.2 0 0 1 0 6M18 6.5a7.8 7.8 0 0 1 0 11',
  muted: 'M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 9.5l5 5M21 9.5l-5 5',
  large: 'M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5',
  small: 'M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5',
  pip: 'M4 5h16v14H4zM12 12h5.5v4.5H12z',
  pause: 'M8 5v14M16 5v14',
  play: 'M7 5l12 7-12 7z',
  chevron: 'M6 9l6 6 6-6',
  right: 'M9 6l6 6-6 6',
  lock: 'M5 11h14v9H5zM8 11V8a4 4 0 0 1 8 0v3',
  clock: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3.5 2',
  external: 'M10 5H5v14h14v-5M13 4h7v7M20 4l-9 9',
  qr: 'M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h2v2h-2zM18 18h2v2h-2zM18.5 14.5h1M14.5 18.5v1',
  people: 'M9 11.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20c0-3.6 2.9-5.5 6.5-5.5s6.5 1.9 6.5 5.5M15.5 4.9a3.5 3.5 0 0 1 0 6.2M17.5 14.9c2.4.6 4 2.3 4 5.1',
  key: 'M8 19a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM11 12l8-8M15.5 7.5l3 3',
};
export type IconName = keyof typeof PATHS;

@Component({
  selector: 'py-icon',
  template: `<svg viewBox="0 0 24 24" [attr.width]="size()" [attr.height]="size()" aria-hidden="true"><path [attr.d]="path()" [class.solid]="solid()" [attr.stroke-width]="stroke()" /></svg>`,
  styles: `
    :host { display: inline-flex; flex: none; }
    path { fill: none; stroke: currentColor; stroke-linecap: round; stroke-linejoin: round; }
    .solid { fill: currentColor; }
  `,
})
export class Icon {
  readonly name = input.required<IconName>();
  readonly size = input(16);
  readonly solid = input(false);
  protected readonly path = computed(() => PATHS[this.name()]);
  // The same line weight on screen at every size.
  protected readonly stroke = computed(() => ((this.name() === 'more' ? 2.6 : 1.4) * 24) / this.size());
}
