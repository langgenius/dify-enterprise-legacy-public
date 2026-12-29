'use client'

import { useCallback, useMemo, useState } from 'react'
import { CartesianGrid, Line, LineChart, ReferenceLine, XAxis, YAxis } from 'recharts'
import type { ChartConfig } from '@/components/ui/chart'
import { ChartContainer, ChartTooltip } from '@/components/ui/chart'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { bytesToKilobytes, bytesToMegabytes, cn } from '@/lib/utils'
import { useGetPluginInstanceStatistics } from '@/services/plugin-manage'
import { useDayjs } from '@/hooks/use-dayjs'
import { Trans, useTranslation } from 'react-i18next'
import type { QueryTimeseriesMetricsReply } from '@/server/api/plugin_manager'
import { usePluginManageStore } from '../tables/plugin-manage-table/store'
import Loading from '../loading'

enum TimeRange {
  OneHour = '1h',
  OneDay = '1d',
  OneWeek = '1w',
}

const getStepMilliseconds = (timeRange: TimeRange): number => {
  switch (timeRange) {
    case TimeRange.OneHour:
      return 30 * 1000
    case TimeRange.OneDay:
      return 5 * 60 * 1000
    case TimeRange.OneWeek:
      return 30 * 60 * 1000
    default:
      return 30 * 1000
  }
}

const transformMetricsData = (
  data: QueryTimeseriesMetricsReply | undefined,
  dayjs: any,
  metricType: 'cpu' | 'memory' | 'network',
  timeRange?: TimeRange,
  selectedContainer?: string,
): {
  chartData: Record<string, number | string | undefined>[];
  referenceLineValue: number | null;
  chartConfig: ChartConfig;
  podContainerKeys: string[];
  containers: string[];
  podContainerMap: Record<string, {
    pod: string;
    container: string
  }>;
} => {
  if (!data?.serieses || data.serieses.length === 0) {
    return {
      chartData: [],
      referenceLineValue: null,
      chartConfig: {},
      podContainerKeys: [],
      containers: [],
      podContainerMap: {},
    }
  }

  let referenceLineValue: number | null = null

  const limitSeries = data.serieses.find(series => series.name?.endsWith('_limit'))
  if (limitSeries) {
    const targetSample = limitSeries.data?.[limitSeries.data.length - 1]
    if (targetSample) {
      referenceLineValue = targetSample.value!
      if (metricType === 'cpu')
        referenceLineValue = referenceLineValue * 1
      else if (metricType === 'memory')
        referenceLineValue = bytesToMegabytes(referenceLineValue)
      else if (metricType === 'network')
        referenceLineValue = bytesToKilobytes(referenceLineValue)
    }
  }
  const colors = [
    'hsl(var(--chart-1))',
    'hsl(var(--chart-2))',
    'hsl(var(--chart-3))',
    'hsl(var(--chart-4))',
    'hsl(var(--chart-5))',
  ]
  const chartConfig: ChartConfig = {}
  const podContainerMap: Record<string, {
    pod: string;
    container: string
  }> = {}
  const timeStringMap = new Map<string, Record<string, number | undefined>>()
  const containersSet = new Set<string>()

  let colorIndex = 0
  data.serieses.forEach((series) => {
    if (series.name?.endsWith('_limit'))
      return

    if (!series.data)
      return
    const podName = (series.labels?.pod || series.labels?.name)?.slice(-8) ?? 'default'
    const containerName = (series.labels?.container || series.labels?.interface) ?? 'default'
    if (metricType !== 'network') {
      containersSet.add(containerName)
      if (selectedContainer && selectedContainer !== 'all' && containerName !== selectedContainer)
        return
    }

    const key = `${podName}[${containerName}]`
    podContainerMap[key] = {
      pod: podName,
      container: containerName,
    }

    if (!chartConfig[key]) {
      chartConfig[key] = {
        label: key,
        color: colors[colorIndex % colors.length],
      }
      colorIndex++
    }

    series.data.forEach((sample) => {
      const timeObj = dayjs(sample.timestamp)
      let timeStr: string
      if (timeRange === TimeRange.OneWeek)
        timeStr = timeObj.format('MM-DD HH:mm')

      else if (timeRange === TimeRange.OneDay)
        timeStr = timeObj.format('HH:mm')

      else
        timeStr = timeObj.format('HH:mm')

      let value = sample.value
      if (value !== undefined) {
        if (metricType === 'cpu')
          value = value * 1
        else if (metricType === 'memory')
          value = bytesToMegabytes(value)
        else if (metricType === 'network')
          value = bytesToKilobytes(value)
        else
          value = value * 1
        value = Math.round(value * 1000000) / 1000000
      }
      if (timeStringMap.has(timeStr)) {
        const originTimeStrObject: Record<string, number | undefined> = timeStringMap.get(timeStr) || {}
        originTimeStrObject[key] = value
        timeStringMap.set(timeStr, originTimeStrObject)
      }
      else {
        timeStringMap.set(timeStr, { [key]: value })
      }
    })
  })
  const chartData: Record<string, number | string | undefined>[] = []
  timeStringMap.forEach((value, key) => {
    chartData.push({
      time: key,
      ...value,
    })
  })
  return {
    chartData,
    referenceLineValue,
    chartConfig,
    podContainerKeys: Object.keys(podContainerMap),
    containers: Array.from(containersSet),
    podContainerMap,
  }
}

const ChartCard = ({ title, data, chartConfig, podContainerKeys, referenceLineValue, podContainerMap }: {
  title: string;
  data: Record<string, number | string | undefined>[];
  chartConfig: ChartConfig;
  referenceLineValue: number | null;
  podContainerKeys: string[];
  podContainerMap: Record<string, {
    pod: string;
    container: string
  }>;
}) => {
  return (
    <div className="rounded-xl border bg-card text-card-foreground shadow-xs">
      <div className="p-6 pt-6">
        <ChartContainer config={chartConfig} className="aspect-auto h-[250px] w-full">
          <LineChart
            data={data}
            margin={{
              top: 12,
              left: 12,
              right: 12,
            }}
          >
            <CartesianGrid vertical={false} />
            <XAxis
              dataKey="time"
              type='category'
              tickLine={false}
              axisLine={false}
              tickMargin={8}
              minTickGap={32}
            />
            <YAxis
              tickLine={false}
              axisLine={false}
              tickMargin={8}
              type='number'
              domain={[0, 'auto']}
            />
            <ChartTooltip
              cursor={false}
              content={({ active, payload }) => {
                if (!active || !payload || payload.length === 0)
                  return null

                const groupedByPod: Record<string, Array<{
                  key: string;
                  container: string;
                  value: any;
                  color: string
                }>> = {}
                payload.forEach((item) => {
                  const key = item.dataKey as string
                  if (key === 'time') return

                  const info = podContainerMap[key]
                  if (!info) return

                  if (!groupedByPod[info.pod])
                    groupedByPod[info.pod] = []

                  groupedByPod[info.pod].push({
                    key,
                    container: info.container,
                    value: item.value,
                    color: item.color || chartConfig[key]?.color || '',
                  })
                })

                return (
                  <div className={cn(
                    'grid min-w-32 items-start gap-1.5 rounded-lg border border-border/50 bg-background px-2.5 py-1.5 text-xs shadow-xl',
                  )}>
                    {Object.entries(groupedByPod).map(([pod, containers]) => (
                      <div key={pod} className="grid gap-1.5">
                        <div className="font-medium text-foreground">{pod}</div>
                        {containers.map(item => (
                          <div key={item.key} className="flex items-center gap-2">
                            <div
                              className="h-2.5 w-2.5 shrink-0 rounded-[2px]"
                              style={{ backgroundColor: item.color }}
                            />
                            <span className="flex-1 text-muted-foreground">
                              {item.container}
                            </span>
                            <span className="font-mono font-medium text-foreground tabular-nums">
                              {item.value}
                            </span>
                          </div>
                        ))}
                      </div>
                    ))}
                  </div>
                )
              }}
            />
            {referenceLineValue !== null && (
              <ReferenceLine
                y={referenceLineValue}
                stroke="hsl(var(--destructive))"
                strokeDasharray="3 3"
                strokeWidth={1.5}
              />
            )}
            {podContainerKeys.map(key => (
              <Line
                key={key}
                dataKey={key}
                type="monotone"
                stroke={chartConfig[key]?.color}
                strokeWidth={2}
                dot={false}
              />
            ))}
          </LineChart>
        </ChartContainer>
        <div className="mt-4 text-center text-sm font-medium text-muted-foreground">
          {title}
        </div>
      </div>
    </div>
  )
}

export const Statistics = ({ pluginInstanceId }: { pluginInstanceId: string }) => {
  const { t } = useTranslation()
  const dayjs = useDayjs()
  const features = usePluginManageStore(s => s.features)

  const [selectedTimeRange, setSelectedTimeRange] = useState<TimeRange>(TimeRange.OneHour)
  const [selectedContainer, setSelectedContainer] = useState<string>('all')
  const [timeRange, setTimeRange] = useState({
    start: dayjs().subtract(1, 'hour').toISOString(),
    end: dayjs().toISOString(),
  })

  const stepMilliseconds = useMemo(() => getStepMilliseconds(selectedTimeRange), [selectedTimeRange])

  const { data: cpuData, isLoading: isLoadingCpu } = useGetPluginInstanceStatistics({
    pluginInstanceId,
    metricName: 'METRIC_NAME_CPU',
    start: timeRange.start,
    end: timeRange.end,
    stepMillis: stepMilliseconds,
  })
  const { data: memoryData, isLoading: isLoadingMemory } = useGetPluginInstanceStatistics({
    pluginInstanceId,
    metricName: 'METRIC_NAME_MEMORY',
    start: timeRange.start,
    end: timeRange.end,
    stepMillis: stepMilliseconds,
  })
  const { data: networkRxData, isLoading: isLoadingNetworkRx } = useGetPluginInstanceStatistics({
    pluginInstanceId,
    metricName: 'METRIC_NAME_NETWORK_RX',
    start: timeRange.start,
    end: timeRange.end,
    stepMillis: stepMilliseconds,
  })
  const { data: networkTxData, isLoading: isLoadingNetworkTx } = useGetPluginInstanceStatistics({
    pluginInstanceId,
    metricName: 'METRIC_NAME_NETWORK_TX',
    start: timeRange.start,
    end: timeRange.end,
    stepMillis: stepMilliseconds,
  })

  const cpuChartData = useMemo(() => {
    return transformMetricsData(cpuData, dayjs, 'cpu', selectedTimeRange, selectedContainer)
  }, [cpuData, dayjs, selectedTimeRange, selectedContainer])

  const memoryChartData = useMemo(() => {
    return transformMetricsData(memoryData, dayjs, 'memory', selectedTimeRange, selectedContainer)
  }, [memoryData, dayjs, selectedTimeRange, selectedContainer])

  const networkRxChartData = useMemo(() => {
    return transformMetricsData(networkRxData, dayjs, 'network', selectedTimeRange, selectedContainer)
  }, [networkRxData, dayjs, selectedTimeRange, selectedContainer])

  const networkTxChartData = useMemo(() => {
    return transformMetricsData(networkTxData, dayjs, 'network', selectedTimeRange, selectedContainer)
  }, [networkTxData, dayjs, selectedTimeRange, selectedContainer])

  const allContainers = useMemo(() => {
    const containers = new Set<string>()
    cpuChartData.containers.forEach(c => containers.add(c))
    memoryChartData.containers.forEach(c => containers.add(c))
    networkRxChartData.containers.forEach(c => containers.add(c))
    networkTxChartData.containers.forEach(c => containers.add(c))
    return Array.from(containers).sort()
  }, [cpuChartData.containers, memoryChartData.containers, networkRxChartData.containers, networkTxChartData.containers])

  const handleChangeTimeRange = useCallback((value: string) => {
    const range = value as TimeRange
    setSelectedTimeRange(range)
    switch (range) {
      case TimeRange.OneHour:
        setTimeRange({
          start: dayjs().subtract(1, 'hour').toISOString(),
          end: dayjs().toISOString(),
        })
        break
      case TimeRange.OneDay:
        setTimeRange({
          start: dayjs().subtract(1, 'day').toISOString(),
          end: dayjs().toISOString(),
        })
        break
      case TimeRange.OneWeek:
        setTimeRange({
          start: dayjs().subtract(1, 'week').toISOString(),
          end: dayjs().toISOString(),
        })
        break
    }
  }, [dayjs])

  const isLoading = isLoadingCpu || isLoadingMemory || isLoadingNetworkRx || isLoadingNetworkTx
  if (!features.metrics?.enabled) {
    return <div className='flex h-96 items-center justify-center'>
      <div className='w-6/12 text-sm text-muted-foreground'>
        <Trans i18nKey='pluginManage.statistics.noData' components={{ strong: <span className='font-medium text-foreground' /> }} />
      </div>
    </div>
  }

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-4">
        <Tabs defaultValue={TimeRange.OneHour} className="w-[400px]" onValueChange={handleChangeTimeRange}>
          <TabsList>
            <TabsTrigger disabled={isLoading} value={TimeRange.OneHour}>{t('statistics.timeRange.oneHour', { ns: 'pluginManage' })}</TabsTrigger>
            <TabsTrigger disabled={isLoading} value={TimeRange.OneDay}>{t('statistics.timeRange.oneDay', { ns: 'pluginManage' })}</TabsTrigger>
            <TabsTrigger disabled={isLoading} value={TimeRange.OneWeek}>{t('statistics.timeRange.oneWeek', { ns: 'pluginManage' })}</TabsTrigger>
          </TabsList>
        </Tabs>
        {allContainers.length > 0 && (
          <div className='flex items-center gap-2'>
            <span className='text-sm text-muted-foreground'>{t('statistics.container.quickCompare', { ns: 'pluginManage' })}:</span>
            <Tabs value={selectedContainer} onValueChange={setSelectedContainer}>
              <TabsList>
                <TabsTrigger disabled={isLoading} value="all">{t('statistics.container.all', { ns: 'pluginManage' })}</TabsTrigger>
                {allContainers.map(container => (
                  <TabsTrigger disabled={isLoading} key={container} value={container}>
                    {t('statistics.container.only', {
                      ns: 'pluginManage',
                      container: container.charAt(0).toUpperCase() + container.slice(1),
                    })}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          </div>
        )}
      </div>

      <div className="grid gap-4">
        {cpuChartData.chartData.length > 0 ? <ChartCard
          title={t('statistics.chartTitles.cpu', { ns: 'pluginManage' })}
          data={cpuChartData.chartData}
          referenceLineValue={cpuChartData.referenceLineValue}
          chartConfig={cpuChartData.chartConfig}
          podContainerKeys={cpuChartData.podContainerKeys}
          podContainerMap={cpuChartData.podContainerMap}
        /> : <div className='flex h-96 items-center justify-center text-sm text-muted-foreground'>
          {isLoadingCpu
            ? <Loading />
            : <span>{t('statistics.noCpuData', { ns: 'pluginManage' })}</span>
          }
        </div>}
        {memoryChartData.chartData.length > 0 ? <ChartCard
          title={t('statistics.chartTitles.memory', { ns: 'pluginManage' })}
          data={memoryChartData.chartData}
          referenceLineValue={memoryChartData.referenceLineValue}
          chartConfig={memoryChartData.chartConfig}
          podContainerKeys={memoryChartData.podContainerKeys}
          podContainerMap={memoryChartData.podContainerMap}
        /> : <div className='flex h-96 items-center justify-center text-sm text-muted-foreground'>
          {isLoadingMemory
            ? <Loading />
            : <span>{t('statistics.noMemoryData', { ns: 'pluginManage' })}</span>
          }
        </div>}
        {networkRxChartData.chartData.length > 0 ? <ChartCard
          title={t('statistics.chartTitles.networkRx', { ns: 'pluginManage' })}
          data={networkRxChartData.chartData}
          referenceLineValue={networkRxChartData.referenceLineValue}
          chartConfig={networkRxChartData.chartConfig}
          podContainerKeys={networkRxChartData.podContainerKeys}
          podContainerMap={networkRxChartData.podContainerMap}
        /> : <div className='flex h-96 items-center justify-center text-sm text-muted-foreground'>
          {isLoadingNetworkRx
            ? <Loading />
            : <span>{t('statistics.noNetworkRxData', { ns: 'pluginManage' })}</span>
          }
        </div>}
        {networkTxChartData.chartData.length > 0 ? <ChartCard
          title={t('statistics.chartTitles.networkTx', { ns: 'pluginManage' })}
          data={networkTxChartData.chartData}
          referenceLineValue={networkTxChartData.referenceLineValue}
          chartConfig={networkTxChartData.chartConfig}
          podContainerKeys={networkTxChartData.podContainerKeys}
          podContainerMap={networkTxChartData.podContainerMap}
        /> : <div className='flex h-96 items-center justify-center text-sm text-muted-foreground'>
          {isLoadingNetworkTx
            ? <Loading />
            : <span>{t('statistics.noNetworkTxData', { ns: 'pluginManage' })}</span>
          }
        </div>}
      </div>
    </div>
  )
}
