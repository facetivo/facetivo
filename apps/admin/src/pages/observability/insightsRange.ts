export const INSIGHTS_RANGES = [7, 30, 90] as const

export function insightsRange(params: URLSearchParams) {
  return INSIGHTS_RANGES.find((days) => String(days) === params.get('days')) ?? 30
}
