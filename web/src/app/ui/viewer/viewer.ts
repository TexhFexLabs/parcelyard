import { NgTemplateOutlet } from '@angular/common';
import { AfterViewInit, Component, ElementRef, TemplateRef, afterRenderEffect, computed, effect, inject, input, linkedSignal, output, signal, untracked, viewChild } from '@angular/core';
import { DomSanitizer } from '@angular/platform-browser';
import { PreviewKind } from '../../core/api';
import { I18n } from '../../core/i18n';
import { isForeignMedia } from '../../core/clock';
import { recall, remember } from '../../core/memory';
import { Origin, Player } from '../../core/player';
import { Icon } from '../icon';
import { Transport } from '../player/transport';
import { Video } from '../player/video';
import { Code } from './code';
import { languageOf } from './highlight';
import { Markdown } from './markdown';
import { Zoom } from './zoom';

/** What the viewer needs to know about a file. The addresses must come from our own API. */
export interface ViewItem {
  id: string;
  name: string;
  size: number;
  kind: PreviewKind;
  /** Where the content for showing comes from. */
  src: string;
  download: string;
  /** Checksum, by which a position is remembered. */
  sha?: string;
  wave?: string;
}
/** What only shows once the file is open. */
export interface Facts {
  width?: number;
  height?: number;
  seconds?: number;
  lines?: number;
}

/** Shows files in the whole window, one after the other. [details] is a template beside it, given the item and its facts. */
@Component({
  selector: 'py-viewer',
  imports: [Code, Icon, Markdown, NgTemplateOutlet, Transport, Video, Zoom],
  templateUrl: './viewer.html',
  styleUrl: './viewer.scss',
})
export class Viewer implements AfterViewInit {
  readonly items = input.required<ViewItem[]>();
  /** Id of the file to begin with. If it changes, the viewer follows. */
  readonly start = input.required<string>();
  readonly details = input<TemplateRef<{ $implicit: ViewItem; facts: Facts }>>();
  /** Where the files come from, for the player and the lock screen. */
  readonly origin = input<Origin>();
  readonly closed = output<void>();
  readonly showing = output<string>();

  protected readonly i18n = inject(I18n);
  protected readonly id = linkedSignal(() => this.start());
  protected readonly at = computed(() => this.items().findIndex((x) => x.id === this.id()));
  protected readonly item = computed<ViewItem | undefined>(() => this.items()[this.at()]);
  /** The parts of the item that decide what is loaded. Other changes must not start it anew. */
  private readonly source = computed(() => ({ src: this.item()?.src ?? '', kind: this.item()?.kind ?? '' }), { equal: (a, b) => a.src === b.src && a.kind === b.kind });
  protected readonly src = computed(() => this.source().src);
  protected readonly kind = computed(() => this.source().kind);
  protected readonly facts = linkedSignal<unknown, Facts>({ source: this.source, computation: () => ({}) });
  protected readonly broken = linkedSignal<unknown, boolean>({ source: this.source, computation: () => false });
  protected readonly text = linkedSignal<unknown, string | null>({ source: this.source, computation: () => null });
  protected readonly truncated = signal(false);
  protected readonly raw = signal(false);
  protected readonly panel = signal(recall('details', ['on', 'off'], 'off') === 'on');
  protected readonly language = computed(() => languageOf(this.item()?.name ?? ''));
  protected readonly isMarkdown = computed(() => ['md', 'markdown'].includes(this.language()));
  protected readonly isProse = computed(() => ['txt', 'md', 'markdown', 'srt', 'vtt'].includes(this.language()));
  protected readonly trusted = computed(() => this.sanitizer.bypassSecurityTrustResourceUrl(this.src()));

  private readonly sanitizer = inject(DomSanitizer);
  private readonly dialog = viewChild.required<ElementRef<HTMLDialogElement>>('dialog');
  private readonly stage = viewChild<ElementRef<HTMLElement>>('stage');
  protected readonly zoom = viewChild(Zoom);
  protected readonly video = viewChild(Video);
  protected readonly player = inject(Player);
  /** Films and sounds that no browser plays. */
  protected readonly foreign = computed(() => (this.broken() ? ['audio', 'video'].includes(this.kind()) : isForeignMedia(this.item()?.name ?? '')));
  private touch: { x: number; y: number } | null = null;

  constructor() {
    effect((done) => {
      const { src, kind } = this.source();
      if (kind !== 'text') return;
      const stop = new AbortController();
      done(() => stop.abort());
      untracked(() => void this.load(src, stop.signal));
    });
    // The arrow keys scroll a text as soon as it is there, unless something else has been chosen meanwhile.
    afterRenderEffect(() => {
      const stage = this.stage()?.nativeElement;
      this.raw();
      if (this.text() !== null && stage && (document.activeElement === stage || document.activeElement === document.body)) stage.querySelector<HTMLElement>('pre, .paper')?.focus({ preventScroll: true });
    });
    // The file may vanish while it is shown, for example because it was deleted elsewhere.
    effect(() => {
      if (this.at() < 0) this.close();
    });
  }

  ngAfterViewInit(): void {
    this.dialog().nativeElement.showModal();
  }
  close(): void {
    this.dialog().nativeElement.close();
  }

  private async load(src: string, signal: AbortSignal): Promise<void> {
    try {
      const res = await fetch(src, { signal });
      if (!res.ok) throw new Error(res.statusText);
      const text = (await res.text()).replace(/\r\n?/g, '\n');
      if (signal.aborted) return;
      this.truncated.set(res.headers.has('X-Truncated'));
      this.text.set(text);
      this.facts.set({ lines: text.split('\n').length - (text.endsWith('\n') ? 1 : 0) });
    } catch {
      if (!signal.aborted) this.broken.set(true);
    }
  }

  protected go(by: number): void {
    const next = this.items()[this.at() + by];
    if (!next) return;
    this.id.set(next.id);
    this.showing.emit(next.id);
  }

  protected togglePanel(): void {
    this.panel.update((p) => !p);
    remember('details', this.panel() ? 'on' : 'off');
  }

  /** Sound belongs to the player at the bottom, so it goes on when this view closes. */
  protected listen(): void {
    const sounds = this.items().filter((x) => x.kind === 'audio');
    this.player.play(sounds, this.id(), this.origin() ?? { name: '', cover: '', accent: '', guarded: true, link: location.pathname + location.search });
  }

  protected key(e: KeyboardEvent): void {
    const on = e.target as HTMLElement;
    if (e.ctrlKey || e.metaKey || e.altKey || /^(INPUT|SELECT|TEXTAREA)$/.test(on.tagName) || on.closest('[role=menu], [popover]')) return;
    if (this.video()?.key(e)) return e.preventDefault();
    const zoom = this.zoom();
    const actions: Record<string, (() => void) | undefined> = {
      ArrowLeft: () => this.go(-1),
      ArrowRight: () => this.go(1),
      Home: this.kind() === 'text' ? undefined : () => this.go(-this.at()),
      End: this.kind() === 'text' ? undefined : () => this.go(this.items().length - 1 - this.at()),
      i: this.details() && (() => this.togglePanel()),
      '+': zoom && (() => zoom.zoom(1.5)),
      '=': zoom && (() => zoom.zoom(1.5)),
      '-': zoom && (() => zoom.zoom(1 / 1.5)),
      '0': zoom && (() => zoom.fit()),
      '1': zoom && (() => zoom.real()),
    };
    const act = actions[e.key];
    if (!act) return;
    e.preventDefault();
    act();
  }

  // Pictures handle fingers themselves. Everything else only knows the swipe to the side.
  protected down(e: PointerEvent): void {
    this.touch = e.pointerType === 'mouse' || !e.isPrimary || (e.target as Element).closest('py-zoom, py-code, py-video, py-scrub, .wide, button') ? null : { x: e.clientX, y: e.clientY };
  }
  protected up(e: PointerEvent): void {
    if (!this.touch) return;
    const way = e.clientX - this.touch.x;
    if (Math.abs(way) > 70 && Math.abs(way) > 2 * Math.abs(e.clientY - this.touch.y)) this.go(way < 0 ? 1 : -1);
    this.touch = null;
  }
}
