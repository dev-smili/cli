import { defineCommand } from 'citty'
import login from './login.ts'

export default defineCommand({
  meta: {
    name: 'gh',
    description: 'GitHub CLI utilities',
  },
  subCommands: {
    login,
  },
})
