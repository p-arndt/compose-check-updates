#!/usr/bin/env node
// Opens the TUI against the demo world, for trying a change by hand.
//
// Same throwaway world as scripts/demo.mjs — a fresh binary, invented stacks,
// a throwaway HOME and the fake registry — but instead of recording it hands
// the terminal to ccu. Quitting ccu tears the world down again.
//
// Usage:
//   node scripts/try.mjs [ccu args…]
import { spawn, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { start as startRegistry } from '../demo/fake-registry.mjs'
import { seed } from '../demo/seed.mjs'

const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const world = path.join(os.tmpdir(), 'ccu-try')
const bin = path.join(world, 'bin', process.platform === 'win32' ? 'ccu.exe' : 'ccu')
const home = path.join(world, 'home')
const stacks = path.join(world, 'stacks')

fs.rmSync(world, { recursive: true, force: true })
fs.mkdirSync(path.dirname(bin), { recursive: true })
fs.mkdirSync(home, { recursive: true })
seed(stacks)

const build = spawnSync('go', ['build', '-o', bin, '.'], { cwd: repo, stdio: 'inherit' })
if (build.status !== 0) process.exit(build.status ?? 1)

const { server, host } = await startRegistry(0)

const child = spawn(bin, process.argv.slice(2), {
  cwd: stacks,
  stdio: 'inherit',
  env: {
    ...process.env,
    // Every config ccu could write lands in the throwaway world.
    HOME: home,
    USERPROFILE: home,
    APPDATA: home,
    XDG_CONFIG_HOME: home,
    CCU_NO_UPDATE_CHECK: '1',
    CCU_REGISTRY_HOST: host,
  },
})

child.on('close', (code) => {
  server.close()
  fs.rmSync(world, { recursive: true, force: true })
  process.exit(code ?? 0)
})
