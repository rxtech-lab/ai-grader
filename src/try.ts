/**
 * Executes a synchronous function and returns a tuple of [result, error].
 * If the function throws an error, the result is null and the error is returned.
 * Similar to Go's error handling pattern.
 *
 * @param fn The synchronous function to execute
 * @returns A tuple containing [result, error]
 */
export function tryReturn<T>(fn: () => T): [T | null, Error | null] {
  try {
    const result = fn();
    return [result, null];
  } catch (error) {
    return [null, error instanceof Error ? error : new Error(String(error))];
  }
}

/**
 * Executes an asynchronous function or promise and returns a tuple of [result, error].
 * If the promise rejects, the result is null and the error is returned.
 * Similar to Go's error handling pattern.
 *
 * @param fn The async function or promise to execute
 * @returns A promise resolving to a tuple containing [result, error]
 */
export async function asyncTryReturn<T>(
  fn: Promise<T> | (() => Promise<T>)
): Promise<[T | null, Error | null]> {
  try {
    const result = await (typeof fn === "function" ? fn() : fn);
    return [result, null];
  } catch (error) {
    return [null, error instanceof Error ? error : new Error(String(error))];
  }
}
