package js

import (
	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
)

// disposablePolyfill provides the explicit-resource-management globals that
// goja does not implement yet (Symbol.dispose/Symbol.asyncDispose,
// SuppressedError, DisposableStack, AsyncDisposableStack) plus the matching
// @@dispose methods on iterator prototypes. `using` declarations still require
// parser support, but the runtime APIs are useful on their own.
const disposablePolyfill = `
(function () {
  "use strict";
  const INTRINSIC_DISPOSE = Symbol.dispose;
  const INTRINSIC_ASYNC_DISPOSE = Symbol.asyncDispose;

  if (typeof Symbol.dispose === "undefined") {
    Object.defineProperty(Symbol, "dispose", {
      value: Symbol("Symbol.dispose"),
      writable: false, enumerable: false, configurable: false
    });
  }
  if (typeof Symbol.asyncDispose === "undefined") {
    Object.defineProperty(Symbol, "asyncDispose", {
      value: Symbol("Symbol.asyncDispose"),
      writable: false, enumerable: false, configurable: false
    });
  }

  if (typeof SuppressedError === "undefined") {
    class SuppressedError extends Error {
      constructor(error, suppressed, message) {
        super(message);
        this.name = "SuppressedError";
        Object.defineProperty(this, "error", {
          value: error, writable: true, enumerable: false, configurable: true
        });
        Object.defineProperty(this, "suppressed", {
          value: suppressed, writable: true, enumerable: false, configurable: true
        });
      }
    }
    Object.defineProperty(globalThis, "SuppressedError", {
      value: SuppressedError, writable: true, enumerable: false, configurable: true
    });
  }

  const DISPOSE = Symbol.dispose;
  const ASYNC_DISPOSE = Symbol.asyncDispose;
  const syncState = new WeakMap();
  const asyncState = new WeakMap();

  function stateOf(map, receiver) {
    const state = map.get(receiver);
    if (state === undefined) {
      throw new TypeError("Illegal invocation");
    }
    return state;
  }

  function suppressed(error, previous) {
    return new SuppressedError(error, previous);
  }

  if (typeof DisposableStack === "undefined") {
    class DisposableStack {
      constructor() {
        syncState.set(this, { disposed: false, resources: [] });
      }
      get disposed() {
        return stateOf(syncState, this).disposed;
      }
      use(value) {
        const state = stateOf(syncState, this);
        if (state.disposed) {
          throw new ReferenceError("DisposableStack is disposed");
        }
        if (value === null || value === undefined) {
          return value;
        }
        const method = value[DISPOSE];
        if (typeof method !== "function") {
          throw new TypeError("Object is not disposable");
        }
        state.resources.push({ kind: "use", method: method, value: value });
        return value;
      }
      adopt(value, onDispose) {
        const state = stateOf(syncState, this);
        if (state.disposed) {
          throw new ReferenceError("DisposableStack is disposed");
        }
        if (typeof onDispose !== "function") {
          throw new TypeError("onDispose is not callable");
        }
        state.resources.push({ kind: "adopt", method: onDispose, value: value });
        return value;
      }
      defer(onDispose) {
        const state = stateOf(syncState, this);
        if (state.disposed) {
          throw new ReferenceError("DisposableStack is disposed");
        }
        if (typeof onDispose !== "function") {
          throw new TypeError("onDispose is not callable");
        }
        state.resources.push({ kind: "defer", method: onDispose, value: undefined });
      }
      move() {
        const state = stateOf(syncState, this);
        if (state.disposed) {
          throw new ReferenceError("DisposableStack is disposed");
        }
        const moved = new DisposableStack();
        const next = stateOf(syncState, moved);
        next.resources = state.resources;
        state.resources = [];
        state.disposed = true;
        return moved;
      }
      dispose() {
        const state = stateOf(syncState, this);
        if (state.disposed) {
          return undefined;
        }
        state.disposed = true;
        let error;
        for (let i = state.resources.length - 1; i >= 0; i--) {
          const resource = state.resources[i];
          try {
            if (resource.kind === "use") {
              resource.method.call(resource.value);
            } else if (resource.kind === "adopt") {
              resource.method.call(undefined, resource.value);
            } else {
              resource.method.call(undefined);
            }
          } catch (e) {
            error = error === undefined ? e : suppressed(e, error);
          }
        }
        state.resources = [];
        if (error !== undefined) {
          throw error;
        }
        return undefined;
      }
    }
    Object.defineProperty(DisposableStack.prototype, Symbol.toStringTag, {
      value: "DisposableStack",
      writable: false, enumerable: false, configurable: true
    });
    Object.defineProperty(DisposableStack.prototype, DISPOSE, {
      value: DisposableStack.prototype.dispose,
      writable: true, enumerable: false, configurable: true
    });
    Object.defineProperty(globalThis, "DisposableStack", {
      value: DisposableStack, writable: true, enumerable: false, configurable: true
    });
  }

  if (typeof AsyncDisposableStack === "undefined") {
    class AsyncDisposableStack {
      constructor() {
        asyncState.set(this, { disposed: false, resources: [] });
      }
      get disposed() {
        return stateOf(asyncState, this).disposed;
      }
      use(value) {
        const state = stateOf(asyncState, this);
        if (state.disposed) {
          throw new ReferenceError("AsyncDisposableStack is disposed");
        }
        if (value === null || value === undefined) {
          // The spec still records the resource so disposeAsync performs at
          // least one await before settling.
          state.resources.push({ kind: "noop", method: undefined, value: undefined });
          return value;
        }
        let method = value[Symbol.asyncDispose];
        if (typeof method !== "function") {
          method = value[DISPOSE];
        }
        if (typeof method !== "function") {
          throw new TypeError("Object is not async disposable");
        }
        state.resources.push({ kind: "use", method: method, value: value });
        return value;
      }
      adopt(value, onDisposeAsync) {
        const state = stateOf(asyncState, this);
        if (state.disposed) {
          throw new ReferenceError("AsyncDisposableStack is disposed");
        }
        if (typeof onDisposeAsync !== "function") {
          throw new TypeError("onDisposeAsync is not callable");
        }
        state.resources.push({ kind: "adopt", method: onDisposeAsync, value: value });
        return value;
      }
      defer(onDisposeAsync) {
        const state = stateOf(asyncState, this);
        if (state.disposed) {
          throw new ReferenceError("AsyncDisposableStack is disposed");
        }
        if (typeof onDisposeAsync !== "function") {
          throw new TypeError("onDisposeAsync is not callable");
        }
        state.resources.push({ kind: "defer", method: onDisposeAsync, value: undefined });
      }
      move() {
        const state = stateOf(asyncState, this);
        if (state.disposed) {
          throw new ReferenceError("AsyncDisposableStack is disposed");
        }
        const moved = new AsyncDisposableStack();
        const next = stateOf(asyncState, moved);
        next.resources = state.resources;
        state.resources = [];
        state.disposed = true;
        return moved;
      }
      disposeAsync() {
        const self = this;
        return (async function () {
          const state = stateOf(asyncState, self);
          if (state.disposed) {
            return undefined;
          }
          state.disposed = true;
          const resources = state.resources;
          state.resources = [];
          let error;
          let needsAwait = false;
          for (let i = resources.length - 1; i >= 0; i--) {
            const resource = resources[i];
            try {
              if (resource.kind === "noop") {
                needsAwait = true;
              } else if (resource.kind === "use") {
                await resource.method.call(resource.value);
              } else if (resource.kind === "adopt") {
                await resource.method.call(undefined, resource.value);
              } else {
                await resource.method.call(undefined);
              }
            } catch (e) {
              error = error === undefined ? e : suppressed(e, error);
            }
          }
          if (needsAwait) {
            await undefined;
          }
          if (error !== undefined) {
            throw error;
          }
          return undefined;
        })();
      }
    }
    Object.defineProperty(AsyncDisposableStack.prototype, Symbol.toStringTag, {
      value: "AsyncDisposableStack",
      writable: false, enumerable: false, configurable: true
    });
    Object.defineProperty(AsyncDisposableStack.prototype, ASYNC_DISPOSE, {
      value: AsyncDisposableStack.prototype.disposeAsync,
      writable: true, enumerable: false, configurable: true
    });
    Object.defineProperty(globalThis, "AsyncDisposableStack", {
      value: AsyncDisposableStack, writable: true, enumerable: false, configurable: true
    });
  }

  // %IteratorPrototype%[@@dispose] calls return() when present.
  if (typeof Iterator === "function" && typeof Iterator.prototype[DISPOSE] === "undefined") {
    Object.defineProperty(Iterator.prototype, DISPOSE, {
      value: function () {
        if (this === null || (typeof this !== "object" && typeof this !== "function")) {
          throw new TypeError("Illegal invocation");
        }
        const method = this.return;
        if (method === undefined) {
          return undefined;
        }
        method.call(this);
        return undefined;
      },
      writable: true, enumerable: false, configurable: true
    });
  }
})();
`

const arrayFromAsyncPolyfill = `
(function () {
  "use strict";
  if (typeof Array.fromAsync === "function") {
    return;
  }
  const MAX_ARRAY_LENGTH = 4294967295;
  const ASYNC_ITERATOR = Symbol.asyncIterator;
  const ITERATOR = Symbol.iterator;
  function isConstructor(fn) {
    if (typeof fn !== "function") {
      return false;
    }
    try {
      Reflect.construct(function () {}, [], fn);
      return true;
    } catch (e) {
      return false;
    }
  }
  function toLength(v) {
    const n = +v;
    if (n !== n || n <= 0) {
      return 0;
    }
    if (n === Infinity) {
      return Number.MAX_SAFE_INTEGER;
    }
    return Math.min(Math.floor(n), Number.MAX_SAFE_INTEGER);
  }

  const holder = {
    fromAsync(items, mapfn, thisArg) {
      const C = this;
      return (async function () {
      if (items === null || items === undefined) {
        throw new TypeError("Array.fromAsync requires an iterable or array-like");
      }
      const mapping = mapfn !== undefined;
      if (mapping && typeof mapfn !== "function") {
        throw new TypeError("mapfn is not callable");
      }
      const map = mapping ? function (value, index) { return mapfn.call(thisArg, value, index); } : undefined;
      const constructor = isConstructor(C);
      let A;
      let k = 0;
      const define = function (value) {
        Object.defineProperty(A, k, { value: value, writable: true, enumerable: true, configurable: true });
        k++;
      };
      const close = async function (iterator) {
        try {
          const ret = iterator.return;
          if (typeof ret === "function") {
            await ret.call(iterator);
          }
        } catch (ignored) {
        }
      };
      const asyncIterator = ASYNC_ITERATOR === undefined ? undefined : items[ASYNC_ITERATOR];
      if (asyncIterator !== undefined && asyncIterator !== null) {
        if (typeof asyncIterator !== "function") {
          throw new TypeError("@@asyncIterator is not callable");
        }
        A = constructor ? new C() : [];
        const iterator = asyncIterator.call(items);
        if (iterator === null || typeof iterator !== "object") {
          throw new TypeError("Iterator is not an object");
        }
        try {
          for (;;) {
            const step = await iterator.next();
            if (step === null || typeof step !== "object") {
              throw new TypeError("Iterator result is not an object");
            }
            if (step.done) {
              break;
            }
            let value = step.value;
            if (mapping) {
              value = await map(value, k);
            }
            define(value);
          }
        } catch (e) {
          await close(iterator);
          throw e;
        }
        A.length = k;
        return A;
      }
      const iteratorMethod = items[ITERATOR];
      if (iteratorMethod !== undefined && iteratorMethod !== null) {
        if (typeof iteratorMethod !== "function") {
          throw new TypeError("@@iterator is not callable");
        }
        A = constructor ? new C() : [];
        const iterator = iteratorMethod.call(items);
        if (iterator === null || typeof iterator !== "object") {
          throw new TypeError("Iterator is not an object");
        }
        try {
          for (;;) {
            const step = iterator.next();
            if (step === null || typeof step !== "object") {
              throw new TypeError("Iterator result is not an object");
            }
            if (step.done) {
              break;
            }
            let value = await step.value;
            if (mapping) {
              value = await map(value, k);
            }
            define(value);
          }
        } catch (e) {
          await close(iterator);
          throw e;
        }
        A.length = k;
        return A;
      }
      const len = toLength(items.length);
      if (!constructor && len > MAX_ARRAY_LENGTH) {
        throw new RangeError("Invalid array length");
      }
      A = constructor ? new C(len) : new Array(len);
      while (k < len) {
        let value = await items[k];
        if (mapping) {
          value = await map(value, k);
        }
        define(value);
      }
      A.length = k;
      return A;
      })();
    }
  };
  const fromAsync = holder.fromAsync;
  Object.defineProperty(fromAsync, "length", { value: 1, writable: false, enumerable: false, configurable: true });
  Object.defineProperty(Array, "fromAsync", {
    value: fromAsync, writable: true, enumerable: false, configurable: true
  });
})();
`

const keyedPromisePolyfill = `
(function () {
  "use strict";
  function isConstructor(fn) {
    if (typeof fn !== "function") {
      return false;
    }
    try {
      Reflect.construct(function () {}, [], fn);
      return true;
    } catch (e) {
      return false;
    }
  }
  function keyedImpl(input, allSettled) {
    try {
      if (input === null || (typeof input !== "object" && typeof input !== "function")) {
        return Promise.reject(new TypeError("Promise keyed input must be an object"));
      }
      const ownKeys = Reflect.ownKeys(input);
      const keys = [];
      for (let i = 0; i < ownKeys.length; i++) {
        const desc = Object.getOwnPropertyDescriptor(input, ownKeys[i]);
        if (desc !== undefined && desc.enumerable) {
          keys.push(ownKeys[i]);
        }
      }
      const values = new Array(keys.length);
      for (let i = 0; i < keys.length; i++) {
        values[i] = input[keys[i]];
      }
      const settled = allSettled ? Promise.allSettled(values) : Promise.all(values);
      return settled.then(function (results) {
        const out = Object.create(null);
        for (let i = 0; i < keys.length; i++) {
          Object.defineProperty(out, keys[i], {
            value: results[i], writable: true, enumerable: true, configurable: true
          });
        }
        return out;
      });
    } catch (e) {
      return Promise.reject(e);
    }
  }
  if (typeof Promise.allKeyed !== "function") {
    const holder = {
      allKeyed(input) {
        if (!isConstructor(this)) {
          throw new TypeError("Promise.allKeyed called on non-constructor");
        }
        return keyedImpl(input, false);
      }
    };
    const fn = holder.allKeyed;
    Object.defineProperty(fn, "length", { value: 1, writable: false, enumerable: false, configurable: true });
    Object.defineProperty(Promise, "allKeyed", {
      value: fn, writable: true, enumerable: false, configurable: true
    });
  }
  if (typeof Promise.allSettledKeyed !== "function") {
    const holder = {
      allSettledKeyed(input) {
        if (!isConstructor(this)) {
          throw new TypeError("Promise.allSettledKeyed called on non-constructor");
        }
        return keyedImpl(input, true);
      }
    };
    const fn = holder.allSettledKeyed;
    Object.defineProperty(fn, "length", { value: 1, writable: false, enumerable: false, configurable: true });
    Object.defineProperty(Promise, "allSettledKeyed", {
      value: fn, writable: true, enumerable: false, configurable: true
    });
  }
})();
`

func installPolyfills(vm *goja.Runtime) {
	for _, src := range []string{disposablePolyfill, arrayFromAsyncPolyfill, keyedPromisePolyfill} {
		if _, err := vm.RunString(src); err != nil {
			log.Errorf("polyfill setup failed: %v", err)
		}
	}
}
