# node_exporter storage collectors

> 文档状态：现行采集器操作参考。

The platform can display node local disk and filesystem metrics when Prometheus has these node_exporter series:

- `node_disk_read_bytes_total`
- `node_disk_written_bytes_total`
- `node_filesystem_size_bytes`
- `node_filesystem_avail_bytes`
- `node_filesystem_files`
- `node_filesystem_files_free`

For a normal node_exporter build, `diskstats` and `filesystem` are default collectors. If the deployed command uses `--collector.disable-defaults`, enable them explicitly:

```bash
/usr/local/bin/node_exporter \
  --collector.textfile.directory=/var/lib/node_exporter/textfile_collector \
  --collector.ethtool \
  --collector.diskstats \
  --collector.filesystem
```

If `--collector.disable-defaults` is not used, the explicit `diskstats` and `filesystem` flags are usually not required. When these metrics are still missing, check the Prometheus scrape or metric relabel rules first because they may be dropping `node_disk_*` or `node_filesystem_*`.

GPFS IO should not rely on node_exporter local disk metrics. Use the GPFS exporter/API metrics for GPFS client or filesystem IO:

- `gpfs_api_node_read_bps`
- `gpfs_api_node_write_bps`
- `gpfs_api_node_read_iops`
- `gpfs_api_node_write_iops`

`node_disk_*` is suitable for local block device IO. It may not represent reads and writes served by GPFS or other network filesystems.
