import { inGerman } from './server-messages';

describe('inGerman', () => {
  it('translates whole messages and those with a detail', () => {
    expect(inGerman('This disk does not exist.')).toBe('Diese Platte gibt es nicht.');
    expect(inGerman('This is not a number: limit')).toBe('Das ist keine Zahl: limit');
    expect(inGerman('This key is not valid for the share “Atlas”.')).toBe('Dieser Schlüssel gilt nicht für die Freigabe „Atlas“.');
  });
  it('leaves alone what it does not know', () => expect(inGerman('Something new.')).toBe('Something new.'));
});
