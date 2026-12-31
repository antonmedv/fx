'use strict'

const console = {
  log: function (...args) {
    const parts = []
    for (const arg of args) {
      if (typeof arg === 'undefined') {
        parts.push('undefined')
      } else if (typeof arg === 'string') {
        parts.push(arg)
      } else {
        parts.push(JSON.stringify(arg, null, 2))
      }
    }
    println(parts.join(' '))
  },
}

const skip = Symbol('skip')

function apply(fn, ...args) {
  if (typeof fn === 'function') return fn(...args)
  return fn
}

function len(x) {
  if (Array.isArray(x)) return x.length
  if (typeof x === 'string') return x.length
  if (typeof x === 'object' && x !== null) return Object.keys(x).length
  throw new Error(`Cannot get length of ${typeof x}`)
}

function uniq(x) {
  if (Array.isArray(x)) return [...new Set(x)]
  throw new Error(`Cannot get unique values of ${typeof x}`)
}

function sort(x) {
  if (Array.isArray(x)) return x.sort()
  throw new Error(`Cannot sort ${typeof x}`)
}

function isFalsely(x) {
  return x === false || x === null || x === undefined
}

function filter(fn) {
  return function (x) {
    if (Array.isArray(x)) {
      return x.filter((v, i) => !isFalsely(fn(v, i)))
    }
    return isFalsely(fn(x)) ? skip : x
  }
}

function map(fn) {
  return function (x) {
    if (Array.isArray(x)) {
      return x.map((v, i) => fn(v, i))
    }
    return fn(x)
  }
}

// __setOwn__ sets obj[key] as an own property, also for key "__proto__",
// which assignment would take as a prototype change.
function __setOwn__(obj, key, value) {
  if (key === '__proto__') {
    Object.defineProperty(obj, key, {value, writable: true, enumerable: true, configurable: true})
  } else {
    obj[key] = value
  }
}

function walk(fn) {
  return function recurse(value, key = null) {
    if (Array.isArray(value)) {
      const mapped = value.map((v, i) => recurse(v, i))
      return fn(mapped, key)
    } else if (value !== null && typeof value === 'object') {
      const result = {}
      for (const [k, v] of Object.entries(value)) {
        __setOwn__(result, k, recurse(v, k))
      }
      return fn(result, key)
    } else {
      return fn(value, key)
    }
  }
}

function sortBy(fn) {
  return function (x) {
    if (!Array.isArray(x)) throw new Error(`Cannot sort ${typeof x}`)
    if (x.length < 2) return x

    // Keep undefined entries and holes at the end, as Array.sort does.
    const keyed = x.map(value => value === undefined ? undefined : {value, key: fn(value)})
    keyed.sort((a, b) => a.key < b.key ? -1 : a.key > b.key ? 1 : 0)
    for (let i = 0; i < keyed.length; i++) {
      if (i in keyed) x[i] = keyed[i]?.value
      else delete x[i]
    }
    return x
  }
}

function sortKeys(x) {
  if (Array.isArray(x)) {
    return x.map(sortKeys)
  }
  if (typeof x === 'object' && x !== null) {
    const sorted = {}
    for (const key of Object.keys(x).sort()) {
      __setOwn__(sorted, key, sortKeys(x[key]))
    }
    return sorted
  }
  return x
}

function groupBy(keyFn) {
  return function (x) {
    const grouped = {}
    for (const item of x) {
      const key = typeof keyFn === 'function' ? keyFn(item) : item[keyFn]
      if (!Object.prototype.hasOwnProperty.call(grouped, key)) {
        Object.defineProperty(grouped, key, {
          value: [],
          writable: true,
          enumerable: true,
          configurable: true,
        })
      }
      grouped[key].push(item)
    }
    return grouped
  }
}

function chunk(size) {
  return function (x) {
    const res = []
    let i = 0
    while (i < x.length) {
      res.push(x.slice(i, i += size))
    }
    return res
  }
}

function zip(...x) {
  if (x.length === 0) return []
  const length = Math.min(...x.map(a => a.length))
  const res = []
  for (let i = 0; i < length; i++) {
    res.push(x.map(a => a[i]))
  }
  return res
}

function flatten(x) {
  if (Array.isArray(x)) return x.flat()
  throw new Error(`Cannot flatten ${typeof x}`)
}

function reverse(x) {
  if (Array.isArray(x)) return x.reverse()
  throw new Error(`Cannot reverse ${typeof x}`)
}

function keys(x) {
  if (typeof x === 'object' && x !== null) return Object.keys(x)
  throw new Error(`Cannot get keys of ${typeof x}`)
}

function values(x) {
  if (typeof x === 'object' && x !== null) return Object.values(x)
  throw new Error(`Cannot get values of ${typeof x}`)
}

function list(x) {
  if (Array.isArray(x)) {
    for (const y of x) console.log(y)
    return skip
  }
  throw new Error(`Cannot list ${typeof x}`)
}

function del(key) {
  return function (x) {
    if (Array.isArray(x)) {
      const copy = [...x]
      copy.splice(key, 1)
      return copy
    }
    if (typeof x === 'object' && x !== null) {
      const copy = {...x}
      delete copy[key]
      return copy
    }
    throw new Error(`Cannot delete key from ${typeof x}`)
  }
}

function exit(code) {
  __exit__(code)
}

function save(x) {
  if (typeof x === 'undefined') throw new Error('Cannot save undefined')
  __save__(__stringify__(x, null, 2))
  return x
}

function toBase64(x) {
  return __toBase64__(x)
}

function fromBase64(x) {
  return __fromBase64__(x)
}

const YAML = {
  stringify: x => __yaml_stringify__(x),
  parse: x => __yaml_parse__(x),
}

const MAML = {
  stringify: x => __maml_stringify__(x),
  parse: x => __maml_parse__(x),
}
