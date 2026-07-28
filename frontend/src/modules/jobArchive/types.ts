import type {
  JobArchiveCurrent,
  JobArchiveHistory,
} from '../../api/jobArchive'

export type JobHistoryTab = 'history' | 'events'

export type ArchiveJob = JobArchiveCurrent | JobArchiveHistory
