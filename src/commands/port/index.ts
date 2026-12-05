import { defineCommand } from 'citty'
import free from './free.ts'

export default defineCommand({
  meta: {
    name: 'port',
    description: 'Network port utilities',
  },
  subCommands: {
    free,
  },
})
