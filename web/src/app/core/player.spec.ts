import { clock, isForeignMedia, marks, thin } from './clock';
import { endingOf, titleOf, trackOf } from './player';
import { MOST_SPOTS, Spots, noteSpot, readSpots, writeSpots } from './positions';

describe('positions', () => {
  const now = 1_800_000_000;
  const none: Spots = new Map();
  it('survive writing and reading', () => {
    const spots = noteSpot(none, 'a', 754.4, 3600, now);
    expect(readSpots(writeSpots(spots), now).get('a')).toEqual({ at: 754, of: 3600, when: now });
  });
  it('forget what has only begun, is over, or is very short', () => {
    const begun = noteSpot(none, 'a', 100, 1000, now);
    expect(begun.size).toBe(1);
    for (const [at, of] of [[2, 1000], [990, 1000], [1000, 1000], [10, 20], [10, NaN], [10, Infinity]]) expect(noteSpot(begun, 'a', at, of, now).size).toBe(0);
    expect(noteSpot(none, '', 100, 1000, now).size).toBe(0);
  });
  it('keep only the latest', () => {
    let spots = none;
    for (let i = 0; i < MOST_SPOTS + 20; i++) spots = noteSpot(spots, 'k' + i, 100, 1000, now + i);
    expect(spots.size).toBe(MOST_SPOTS);
    expect([spots.has('k19'), spots.has('k20')]).toEqual([false, true]);
  });
  it('do not trust what is stored', () => {
    for (const raw of [null, '', 'x', '[]', 'null', '5', '{"a":5}', '{"a":[1,2]}', '{"a":["1",2,3]}', `{"a":[9,5,${now}]}`, '{"a":[100,1000,1]}']) expect(readSpots(raw, now).size).toBe(0);
  });
});

describe('clock', () => {
  it('writes times', () => expect([0, 5.9, 75, 3675, NaN, -3].map(clock)).toEqual(['0:00', '0:05', '1:15', '1:01:15', '0:00', '0:00']));
  it('has a ruler for every length', () => {
    for (const s of [0, 0.5, 12, 200, 3000, 40_000, 500_000]) expect(marks(s).length).toBeLessThanOrEqual(6);
    expect(marks(200)).toEqual([0, 60, 120, 180]);
  });
  it('makes fewer bars without losing the peaks', () => {
    expect(thin([0, 255, 0, 0, 51, 0], 3)).toEqual([1, 0, 0.2]);
    expect(thin([255, 0], 90)).toEqual([1, 0]);
  });
});

describe('names', () => {
  it('lose their ending', () => expect(['a.b.mp3', '.mp3', 'none', 'Episode 1.5 part two'].map(titleOf)).toEqual(['a.b', '.mp3', 'none', 'Episode 1.5 part two']));
  it('tell the format', () => expect(['a.mp3', 'none'].map(endingOf)).toEqual(['MP3', '']));
  it('know what no browser plays', () => expect(['a.MKV', 'b.avi', 'c.mp4', 'd.mp3', 'e.ts'].map(isForeignMedia)).toEqual([true, true, false, false, false]));
  it('only ask for waveforms that can exist', () => {
    const of = (name: string) => trackOf({ id: 'x', name, size: 1 }, '/f/', '/d').wave;
    expect([of('a.mp3'), of('a.WAV'), of('a.flac')]).toEqual(['/f/x/wave', '/f/x/wave', undefined]);
  });
});
