#!/usr/bin/env node
import { defineCommand, runMain } from 'citty'
import gh from './commands/gh/index.ts'
import git from './commands/git/index.ts'
import port from './commands/port/index.ts'

const main = defineCommand({
  meta: {
    name: 'smili',
    description: 'Everyday developer utilities',
  },
  subCommands: {
    gh,
    git,
    port,
  },
})

runMain(main)
