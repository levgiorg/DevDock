import type { ReactNode } from 'react'
import styles from './landing.module.css'

export function StatsIcon({ metric = 'stats' }: { metric?: 'stats' | 'cpu' | 'memory' | 'disk' | 'network' | 'energy' }) {
  const paths = {
    stats: 'M1 8h3l2-4 3 8 2-4h4',
    cpu: 'M5 5h6v6H5zM2.5 4v8h11V4zM5 2v2m3-2v2m3-2v2M5 12v2m3-2v2m3-2v2',
    memory: 'M1 4h14v7H1zM4 6v3m4-3v3m4-3v3M4 11v2m4-2v2m4-2v2',
    disk: 'M2 5l2-3h8l2 3v8H2zM2 8h12m-4 2.5h2',
    network: 'M8 1.5a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13Zm0 0a2.8 6.5 0 1 1 0 13 2.8 6.5 0 0 1 0-13ZM2 8h12',
    energy: 'M9 1 3 9h4l-1 6 7-9H8l1-5Z',
  }
  return <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
    <path d={paths[metric]} stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
}

function Card({ title, metric, children }: { title: string; metric: 'cpu' | 'memory' | 'disk' | 'network' | 'energy'; children: ReactNode }) {
  return <section className={styles.statsCard}>
    <h3><StatsIcon metric={metric} />{title}</h3>
    {children}
  </section>
}

function Trend({ values, max }: { values: number[]; max: number }) {
  const points = values.map((value, i) => `${i * 160 / (values.length - 1)},${16.2 - value / max * 14.4}`).join(' ')
  return <svg className={styles.statsTrend} viewBox="0 0 160 18" preserveAspectRatio="none" aria-hidden="true">
    <polyline points={points} fill="none" stroke="#6ec7ed" strokeWidth="1.25" vectorEffect="non-scaling-stroke" />
  </svg>
}

function Rate({ label, value }: { label: string; value: string }) {
  return <div className={styles.statsRate}><span>{label}</span><strong>{value}</strong></div>
}

export function MacStatsDashboard() {
  return <>
    <div className={`${styles.popSection} ${styles.statsGrid}`}>
      <Card title="CPU" metric="cpu">
        <strong className={styles.statsValue}>22%</strong>
        <span>All cores</span>
        <Trend values={[7, 9, 6, 9, 12, 38, 22, 12, 61, 43, 16, 22]} max={100} />
      </Card>
      <Card title="Memory" metric="memory">
        <strong className={styles.statsValue}>13.2 GB</strong>
        <span>of 16 GB used</span>
        <div className={styles.statsMeter} aria-hidden="true"><span style={{ width: '82.5%' }} /></div>
      </Card>
      <Card title="Disk" metric="disk">
        <strong className={styles.statsValue}>186 GB</strong>
        <span>Available on home volume</span>
        <Rate label="Read" value="2.1 MB/s" />
        <Rate label="Write" value="540.0 KB/s" />
        <Trend values={[0.8, 1.2, 1, 0.6, 2.1, 5, 1.8, 2.7, 0.8, 1.5, 2.64]} max={5} />
        <span>Internal drives</span>
      </Card>
      <Card title="Network" metric="network">
        <strong className={styles.statsValue}>3.4 MB/s</strong>
        <span>Combined throughput</span>
        <Rate label="Received" value="3.1 MB/s" />
        <Rate label="Sent" value="300.0 KB/s" />
        <Trend values={[0.7, 1, 1.1, 3.8, 1.4, 2.1, 3.2, 1, 4, 2.3, 3.4]} max={4} />
        <span>Wi-Fi and Ethernet</span>
      </Card>
      <Card title="Energy" metric="energy">
        <div className={styles.statsPower}><strong className={styles.statsValue}>76%</strong><span>On battery</span></div>
        <span>About 5h 10m remaining</span>
        <div className={styles.statsRate}><span>Thermal: Normal</span><span>Low Power Mode: Off</span></div>
      </Card>
    </div>
    <div className={`${styles.popSection} ${styles.statsFoot}`}>Sample readings · Live updates in the native app</div>
  </>
}
