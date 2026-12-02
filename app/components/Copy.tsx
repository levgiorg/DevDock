import styles from './landing.module.css'
import { LanguageHeadline } from './LanguageHeadline'
import {
  AppleIcon,
  ClaudeIcon,
  CodexIcon,
  Colon,
  type ColonState,
  ConductorIcon,
  GitHubIcon,
  PaneIcon,
} from './icons'
import { portColor } from './servers'
import { DOWNLOAD_URL, GITHUB_URL } from './sections'

// Marketing copy for each section. Shared by the laptop screen and the small-screen layout.

function PortLabel({ port, colon, label }: { port: string; colon: ColonState; label: string }) {
  return (
    <div className={styles.portLabel}>
      <Colon state={colon} color={portColor(port)} />
      <span className={styles.portLabelPort} style={{ color: portColor(port) }}>
        {port}
      </span>
      <span className={styles.portLabelName}>{label}</span>
    </div>
  )
}

export function Cta({ stars, location }: { stars: number | null; location: string }) {
  return (
    <div className={styles.cta}>
      <div className={styles.ctaButtons}>
        <a className={styles.download} href={DOWNLOAD_URL}>
          <AppleIcon />
          Download for macOS
        </a>
        <a className={styles.github} href={GITHUB_URL} target="_blank" rel="noopener noreferrer">
          <GitHubIcon />
          Star on GitHub
          {stars !== null && <span className={styles.githubCount}>{stars}</span>}
        </a>
      </div>
      <p className={styles.ctaMeta}>Free and open source · macOS 14 or later · No account</p>
    </div>
  )
}

const TOOLS = [
  { name: 'Claude Code', detail: 'claude --resume', icon: <ClaudeIcon color="#F5F5F7" size={14} width={1.3} /> },
  { name: 'Codex', detail: 'codex resume', icon: <CodexIcon color="#F5F5F7" size={14} width={1.1} /> },
  { name: 'Conductor', detail: 'workspace name', icon: <ConductorIcon /> },
  { name: 'Pane', detail: 'opens the terminal', icon: <PaneIcon /> },
]

const COMMANDS = [
  { name: 'wtp', detail: 'Browse, open and stop servers' },
  { name: 'wtp list --port 3000', detail: 'Look up one port' },
  { name: 'wtp list --json', detail: 'For scripts and agents' },
  { name: 'wtp language en', detail: 'Use English throughout' },
]

const FACTS = [
  { name: 'Native', detail: 'Swift, no Electron, no Dock icon.' },
  { name: 'Private', detail: 'Nothing leaves your Mac.' },
  { name: 'Shortcut', detail: '⌥⌘P', mono: true },
]

export function SectionCopy({ index, stars }: { index: number; stars: number | null }) {
  switch (index) {
    case 0:
      return (
        <div className={styles.copy}>
          <h1 className={styles.headline}>Every dev server on your Mac, in the menu bar.</h1>
          <p className={styles.body}>
            See the branch, agent session, and resource usage for each active listener. Review and stop a service when you’re done with it. Open history for stopped containers and previous hosts, or hover over the memory bar for a breakdown of Mac memory use.
          </p>
          <Cta stars={stars} location="hero" />
        </div>
      )
    case 1:
      return (
        <div className={styles.copy}>
          <PortLabel port="3000" colon="on" label="Sessions" />
          <h2 className={styles.headline}>Knows which agent started it.</h2>
          <p className={styles.body}>
            Servers launched by Claude Code, Codex, Conductor or Pane link back to the session that started them. Pick up
            the conversation or check the branch. Open Sessions for separate, read-only agent activity, even without a server.
          </p>
          <ul className={styles.list}>
            {TOOLS.map((tool) => (
              <li key={tool.name} className={styles.listRow}>
                <span className={styles.toolIcon}>{tool.icon}</span>
                <span className={styles.listName}>{tool.name}</span>
                <span className={styles.listDetail}>{tool.detail}</span>
              </li>
            ))}
          </ul>
        </div>
      )
    case 2:
      return (
        <div className={styles.copy}>
          <PortLabel port="6006" colon="amber" label="Leaks" />
          <h2 className={styles.headline}>Notices before your fans do.</h2>
          <p className={styles.body}>
            When a server passes 2 GB or grows 500 MB in ten minutes, the menu bar turns amber and you get one quiet
            notification. Crashed, hung and failed preview builds get flagged too.
          </p>
        </div>
      )
    case 3:
      return (
        <div className={styles.copy}>
          <PortLabel port="8000" colon="idle" label="Clean up" />
          <h2 className={styles.headline}>Stops the ones you forgot.</h2>
          <p className={styles.body}>
            Clean up selects servers from deleted worktrees or idle for hours. Tick the ones to go and DevDock stops
            only a freshly verified listener after confirmation, keeping sibling servers separate. Postgres and Redis are protected by default.
          </p>
        </div>
      )
    case 4:
      return (
        <div className={styles.copy}>
          <PortLabel port="5173" colon="on" label="Terminal" />
          <h2 className={styles.headline}>DevDock Terminal</h2>
          <p className={styles.body}>
            Type <span className={styles.inlineMono}>wtp</span> for the same servers, details and Clean up in your
            terminal, in its own colours. Click the window and try it: arrow keys to move, space for actions, q to quit.
          </p>
          <ul className={styles.list}>
            {COMMANDS.map((command) => (
              <li key={command.name} className={styles.listRow}>
                <span className={`${styles.listName} ${styles.inlineMono}`}>{command.name}</span>
                <span className={styles.factDetail}>{command.detail}</span>
              </li>
            ))}
          </ul>
        </div>
      )
    case 5:
      return (
        <div className={styles.copy}>
          <PortLabel port="8080" colon="on" label="English interface" />
          <LanguageHeadline />
          <p className={styles.body}>
            The app, terminal and website use English throughout.
          </p>
          <p className={styles.body}>
            Project names, paths and commands stay as you wrote them. Unicode names remain fully supported.
          </p>
          <a className={styles.github} href="/guides/change-app-language">About the English interface <span aria-hidden>↗</span></a>
        </div>
      )
    default:
      return (
        <div className={styles.copy}>
          <h2 className={styles.headline}>Know what’s running.</h2>
          <p className={styles.body}>Ports, projects and containers, one menu bar away.</p>
          <Cta stars={stars} location="get-it" />
          <ul className={styles.list}>
            {FACTS.map((fact) => (
              <li key={fact.name} className={styles.listRow} style={{ height: 44 }}>
                <span className={styles.listName} style={{ flexGrow: 0, width: 120 }}>
                  {fact.name}
                </span>
                <span className={fact.mono ? styles.listDetail : styles.factDetail}>{fact.detail}</span>
              </li>
            ))}
          </ul>
        </div>
      )
  }
}
