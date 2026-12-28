import { Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Api, Choice, Platform, Share, ShareKind, ShareRules, StoredFile } from '../core/api';
import { I18n } from '../core/i18n';
import { Session } from '../core/session';
import { Storage } from '../core/storage';
import { Toasts } from '../core/toasts';
import { Copy } from '../ui/copy';
import { Dialog } from '../ui/dialog';
import { Icon } from '../ui/icon';
import { LinkRules, RuleForm } from '../ui/link-rules';
import { Picker } from '../ui/picker';
import { QrDialog } from '../ui/qr-dialog';
import { StorageChoice } from '../ui/storage-choice';
import { Info } from '../ui/info';

/** Creates a share of any kind, or with [share] a new version of one. */
@Component({
  selector: 'py-share-dialog',
  imports: [Copy, Dialog, FormsModule, Icon, Info, LinkRules, Picker, QrDialog, RouterLink, StorageChoice],
  templateUrl: './share-dialog.html',
  styleUrl: './share-dialog.scss',
})
export class ShareDialog implements OnInit {
  readonly fileIds = input<string[]>([]);
  /** Starts with this folder: to share it with everything below, or to receive files in it. */
  readonly start = input<{ kind: ShareKind; id: string; name: string }>();
  readonly share = input<Share>();
  readonly closed = output<void>();
  readonly saved = output<Share>();

  protected readonly i18n = inject(I18n);
  protected readonly systems: Platform[] = ['', 'mac', 'windows', 'linux', 'android', 'ios'];
  protected readonly kinds: ShareKind[] = ['files', 'folder', 'request'];
  protected readonly kind = signal<ShareKind>('files');
  protected readonly folder = signal<string | null>(null);
  protected readonly folderName = signal('');
  /** False as long as the folder it was opened with holds. */
  protected readonly choosing = signal(true);
  protected readonly rules = new RuleForm();
  protected readonly qr = signal(false);
  protected readonly files = signal<StoredFile[]>([]);
  protected readonly picking = signal(false);
  protected readonly name = signal('');
  protected readonly label = signal('');
  protected readonly notes = signal('');
  protected readonly store = inject(Storage);
  protected readonly session = inject(Session);
  protected readonly storage = signal<Choice>('');
  protected readonly sizes = computed(() => this.files().map((f) => f.size));
  /** Says right here why a copy in R2 would not be used. */
  protected readonly problem = computed(() => {
    if ((this.storage() || this.store.fallback()) !== 'r2') return '';
    const why = this.rules.password() !== null ? 'password' : this.rules.limit() !== null ? 'limit' : this.store.enabled() ? '' : 'off';
    return why && `${this.i18n.t().storage.states.server}: ${this.i18n.t().storage.reasons[why]}`;
  });
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly result = signal<Share | null>(null);
  protected readonly chosen = computed(() => this.files().map((f) => f.id));
  protected readonly complete = computed(
    () =>
      (this.kind() === 'files' ? this.files().length > 0 : !!this.folder()) && (!!this.share() || this.name().trim() !== '') && this.rules.valid(),
  );

  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  ngOnInit(): void {
    const start = this.start();
    if (start) {
      this.kind.set(start.kind);
      this.folder.set(start.id);
      this.folderName.set(start.name);
      this.name.set(start.name);
      this.choosing.set(false);
    }
    this.picking.set(!this.fileIds().length);
    void this.loadFiles();
  }

  private async loadFiles(): Promise<void> {
    try {
      const files = await Promise.all(this.fileIds().map((id) => this.api.get<StoredFile>('/files/' + id)));
      this.files.set(files);
      if (files.length === 1 && !this.name()) this.name.set(files[0].name.replace(/\.[^.]+$/, ''));
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected toggle(f: StoredFile): void {
    this.files.update((l) => (l.some((x) => x.id === f.id) ? l.filter((x) => x.id !== f.id) : [...l, f]));
  }
  protected setPlatform(f: StoredFile, platform: Platform): void {
    this.files.update((l) => l.map((x) => (x === f ? { ...x, platform } : x)));
  }

  protected async submit(): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    const version = { label: this.label().trim(), notes: this.notes(), files: this.files().map((f) => ({ fileId: f.id, platform: f.platform })) };
    try {
      const share = this.share();
      if (share) {
        this.saved.emit(await this.api.post<Share>(`/shares/${share.id}/versions`, version));
        return this.closed.emit();
      }
      const rules: ShareRules = { ...this.rules.toInput(), name: this.name() };
      if (this.kind() === 'request') delete rules.maxDownloads;
      else if (this.storage()) rules.storage = this.storage();
      const made = await this.api.post<Share>('/shares', this.kind() === 'files' ? { ...rules, version } : { ...rules, kind: this.kind(), folder: this.folder() });
      this.result.set(made);
      this.saved.emit(made);
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }
}
