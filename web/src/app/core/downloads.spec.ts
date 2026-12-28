import { TestBed } from '@angular/core/testing';
import { Api } from './api';
import { Downloads } from './downloads';
import { Toasts } from './toasts';

describe('Downloads', () => {
  type Report = { done: number; total: number; ended: boolean } | null;
  let reports: (at: number) => Report;
  let downloads: Downloads;
  let said: string[];
  const seen: number[] = [];

  beforeEach(() => {
    vi.useFakeTimers();
    const began = performance.now();
    said = [];
    seen.length = 0;
    TestBed.configureTestingModule({
      providers: [
        { provide: Api, useValue: { call: () => { const r = reports(performance.now() - began); return r ? Promise.resolve(r) : Promise.reject(new Error('404')); } } },
        { provide: Toasts, useValue: { show: (t: string) => said.push(t) } },
      ],
    });
    downloads = TestBed.inject(Downloads);
  });
  afterEach(() => vi.useRealTimers());

  const click = () => {
    const a = document.createElement('a');
    a.href = '/d/x/y/a.zip';
    a.setAttribute('download', '');
    a.addEventListener('click', (e) => e.preventDefault());
    document.body.append(a);
    a.click();
    a.remove();
  };
  const wait = async (seconds: number) => {
    for (let i = 0; i < seconds * 10; i++) {
      await vi.advanceTimersByTimeAsync(100);
      seen.push(...downloads.list().map((d) => d.done));
    }
  };

  it('shows a bar once bytes flow, and takes it away in the end', async () => {
    reports = (at) => ({ done: Math.min(100, Math.floor(at / 100)), total: 100, ended: at >= 10_000 });
    click();
    await wait(5);
    expect(downloads.list()).toHaveLength(1);
    expect(downloads.list()[0].speed).toBeGreaterThan(0);
    await wait(14);
    expect(downloads.list()).toHaveLength(0);
    expect(Math.min(...seen)).toBeGreaterThan(0);
    expect(said).toEqual([]);
  });
  it('only says that it has started if nobody reports', async () => {
    reports = () => null;
    click();
    await wait(30);
    expect(seen).toEqual([]);
    expect(said).toHaveLength(1);
  });
  it('shows no bar while the browser still asks, and nothing if the answer is no', async () => {
    reports = (at) => ({ done: 5, total: 100, ended: at > 4000 });
    click();
    await wait(20);
    expect(seen).toEqual([]);
    expect(said).toEqual([]);
  });
  it('tells several apart and lets one be closed', async () => {
    reports = (at) => ({ done: Math.floor(at / 100), total: 10_000, ended: false });
    click();
    click();
    await wait(4);
    expect(downloads.list()).toHaveLength(2);
    downloads.close(downloads.list()[0].number);
    await wait(3);
    expect(downloads.list()).toHaveLength(1);
  });
  it('says so if a download breaks off', async () => {
    reports = (at) => ({ done: Math.min(30, Math.floor(at / 100)), total: 100, ended: at > 3000 });
    click();
    await wait(6);
    expect(downloads.list()[0].state).toBe('broken');
    await wait(14);
    expect(downloads.list()).toHaveLength(0);
  });
});
