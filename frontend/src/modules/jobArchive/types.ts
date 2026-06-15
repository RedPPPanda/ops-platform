import type {
  JobArchiveCurrent,
  JobArchiveHistory,
} from '../../api/jobArchive'

export type JobHistoryTab = 'current' | 'history' | 'events'

export type ArchiveJob = JobArchiveCurrent | JobArchiveHistory
