import { TestBed } from '@angular/core/testing';
import { Api } from './api';
import { Session, Status } from './session';

describe('session', () => {
  it('knows what each role may do, and nothing without an answer', async () => {
    let answer: Partial<Status> = {};
    TestBed.configureTestingModule({ providers: [{ provide: Api, useValue: { get: async () => answer } }] });
    const session = TestBed.inject(Session);
    expect([session.admin(), session.mayChange()]).toEqual([false, false]);
    for (const [role, admin, change] of [['admin', true, true], ['member', false, true], ['reader', false, false], ['', false, false]] as const) {
      answer = { signedIn: role !== '', role, name: role };
      expect(await session.check()).toBe(role !== '');
      expect([session.admin(), session.mayChange()]).toEqual([admin, change]);
    }
  });
});
