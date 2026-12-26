import type { BlueprintOptions } from '../api/gen/types.gen'
import { STATIC } from '../mock/static'

const { node_kinds, events, type_groups } = STATIC.blueprint_options

export const OPTIONS: Pick<BlueprintOptions, 'node_kinds' | 'events' | 'type_groups'> = { node_kinds, events, type_groups }
