import { afterAll } from 'vitest';

// Preact runs effects up to 35 ms after a render and then needs the page's cancelAnimationFrame: without the
// wait, a busy machine closes jsdom first, and the run fails although every test passed.
const effectsMs = 50;
const later = globalThis.setTimeout; // a test may leave fake timers on

afterAll(
  () =>
    new Promise<void>((resolve) => {
      later(resolve, effectsMs);
    }),
);
