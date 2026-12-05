import { defineCommand } from 'citty'
import clean from './clean.ts'

export default defineCommand({
  meta: {
    name: 'git',
    description: 'Git utilities',
  },
  subCommands: {
    clean,
  },
})
