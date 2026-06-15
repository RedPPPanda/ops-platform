export type ExtractPresetType = 'cluster' | 'node' | 'job'

export function extractRulePreset(type: ExtractPresetType) {
  if (type === 'cluster') {
    return {
      scopeType: 'cluster',
      rule: {
        subject_type: 'cluster',
        subject_key: '{{labels.site}}',
        value: '{{value}}',
        include_raw_labels: true,
        labels: { site: '{{labels.site}}' },
      },
    }
  }

  if (type === 'node') {
    return {
      scopeType: 'node',
      rule: {
        subject_type: 'node',
        subject_key: '{{labels.instance|hostname}}',
        node_key: '{{labels.instance|hostname}}',
        value: '{{value}}',
        include_raw_labels: true,
        labels: {
          instance: '{{labels.instance}}',
          hostname: '{{labels.instance|hostname}}',
          site: '{{labels.site}}',
        },
      },
    }
  }

  return {
    scopeType: 'job',
    rule: {
      subject_type: 'job',
      subject_key: '{{labels.job_id|or:jobid}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: {
        job_id: '{{labels.job_id|or:jobid}}',
        user: '{{labels.user}}',
        node: '{{labels.instance|hostname}}',
        state: '{{labels.state}}',
      },
    },
  }
}
