import { markRaw } from 'vue'
import DecisionNode from './DecisionNode.vue'
import EventSourceNode from './EventSourceNode.vue'
import RecordSinkNode from './RecordSinkNode.vue'
import StopNode from './StopNode.vue'

export const nodeTypes = {
  event_source: markRaw(EventSourceNode),
  decision: markRaw(DecisionNode),
  record_sink: markRaw(RecordSinkNode),
  stop: markRaw(StopNode),
}
