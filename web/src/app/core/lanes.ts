/** Does the same for many things, a few at a time. After the first error nothing new is begun, and it is thrown. */
export async function inLanes<T>(list: readonly T[], what: (x: T) => Promise<unknown>, lanes = 6): Promise<void> {
  let next = 0;
  let failed = false;
  await Promise.all(
    Array.from({ length: Math.min(lanes, list.length) }, async () => {
      while (next < list.length && !failed) {
        try {
          await what(list[next++]);
        } catch (err) {
          failed = true;
          throw err;
        }
      }
    }),
  );
}
