import type { ComponentType } from 'react'
import {
  BoltIcon,
  BookmarkIcon,
  CalendarDaysIcon,
  ChartBarIcon,
  ClockIcon,
  CloudIcon,
  CodeBracketIcon,
  CpuChipIcon,
  CubeIcon,
  DocumentTextIcon,
  GlobeAltIcon,
  RssIcon,
} from '@heroicons/react/24/outline'
import type {
  ActionWidgetConfig,
  BookmarksWidgetConfig,
  CalendarWidgetConfig,
  CardSize,
  ClockWidgetConfig,
  CustomApiWidgetConfig,
  DockerContainersWidgetConfig,
  EmbedWidgetConfig,
  FredWidgetConfig,
  NoteWidgetConfig,
  RssWidgetConfig,
  Snapshot,
  SystemStatsWidgetConfig,
  WeatherWidgetConfig,
  Widget,
  WidgetTypeMeta,
} from '@/types'
import ClockWidget from '@/components/widgets/renderers/ClockWidget'
import NoteWidget from '@/components/widgets/renderers/NoteWidget'
import BookmarksWidget from '@/components/widgets/renderers/BookmarksWidget'
import EmbedWidget from '@/components/widgets/renderers/EmbedWidget'
import WeatherWidget from '@/components/widgets/renderers/WeatherWidget'
import CustomApiWidget from '@/components/widgets/renderers/CustomApiWidget'
import RssWidget from '@/components/widgets/renderers/RssWidget'
import SystemStatsWidget from '@/components/widgets/renderers/SystemStatsWidget'
import DockerContainersWidget from '@/components/widgets/renderers/DockerContainersWidget'
import CalendarWidget from '@/components/widgets/renderers/CalendarWidget'
import FredWidget from '@/components/widgets/renderers/FredWidget'
import ActionWidget from '@/components/widgets/renderers/ActionWidget'
import ClockForm from '@/components/widgets/forms/ClockForm'
import NoteForm from '@/components/widgets/forms/NoteForm'
import BookmarksForm from '@/components/widgets/forms/BookmarksForm'
import EmbedForm from '@/components/widgets/forms/EmbedForm'
import WeatherForm from '@/components/widgets/forms/WeatherForm'
import CustomApiForm from '@/components/widgets/forms/CustomApiForm'
import RssForm from '@/components/widgets/forms/RssForm'
import SystemStatsForm from '@/components/widgets/forms/SystemStatsForm'
import DockerContainersForm from '@/components/widgets/forms/DockerContainersForm'
import CalendarForm from '@/components/widgets/forms/CalendarForm'
import FredForm from '@/components/widgets/forms/FredForm'
import ActionForm from '@/components/widgets/forms/ActionForm'

export interface WidgetRendererProps<C> {
  widget: Widget
  config: C
  cardSize: CardSize
  openInNewTab: boolean
  // Latest data of a polled widget; WidgetCard handles loading and errors
  // before there is a payload
  snapshot?: Snapshot
}

export interface WidgetFormProps<C> {
  config: C
  onChange: (config: C) => void
  disabled?: boolean
  // The type's metadata from the backend (e.g. which integrations it reads)
  meta?: WidgetTypeMeta
}

// The types this version knows; also the keys of their name and
// description in widgets.types
export type WidgetType =
  | 'clock'
  | 'markdown'
  | 'bookmarks'
  | 'weather'
  | 'rss'
  | 'custom_api'
  | 'system_stats'
  | 'docker_containers'
  | 'calendar'
  | 'iframe'
  | 'fred'
  | 'action'

// Frontend half of a widget type. Sizes, category and integration needs
// come from the backend (GET /widgets/types).
export interface WidgetDefinition<C = Record<string, unknown>> {
  type: WidgetType
  icon: ComponentType<{ className?: string }>
  // The backend polls it; the renderer needs a snapshot
  polled?: boolean
  defaultConfig: C
  Renderer: ComponentType<WidgetRendererProps<C>>
  ConfigForm: ComponentType<WidgetFormProps<C>>
}

// Erases the config type so every definition fits in one map
function defineWidget<C>(definition: WidgetDefinition<C>): WidgetDefinition {
  return definition as unknown as WidgetDefinition
}

const definitions: WidgetDefinition[] = [
  defineWidget<ClockWidgetConfig>({
    type: 'clock',
    icon: ClockIcon,
    defaultConfig: { timezone: '', hour12: false, show_seconds: false, date_format: 'short' },
    Renderer: ClockWidget,
    ConfigForm: ClockForm,
  }),
  defineWidget<NoteWidgetConfig>({
    type: 'markdown',
    icon: DocumentTextIcon,
    defaultConfig: { content: '' },
    Renderer: NoteWidget,
    ConfigForm: NoteForm,
  }),
  defineWidget<BookmarksWidgetConfig>({
    type: 'bookmarks',
    icon: BookmarkIcon,
    defaultConfig: { items: [] },
    Renderer: BookmarksWidget,
    ConfigForm: BookmarksForm,
  }),
  defineWidget<WeatherWidgetConfig>({
    type: 'weather',
    icon: CloudIcon,
    polled: true,
    defaultConfig: { location: '', units: 'metric' },
    Renderer: WeatherWidget,
    ConfigForm: WeatherForm,
  }),
  defineWidget<RssWidgetConfig>({
    type: 'rss',
    icon: RssIcon,
    polled: true,
    defaultConfig: { feeds: [''], limit: 10, verify_tls: true },
    Renderer: RssWidget,
    ConfigForm: RssForm,
  }),
  defineWidget<CustomApiWidgetConfig>({
    type: 'custom_api',
    icon: CodeBracketIcon,
    polled: true,
    defaultConfig: {
      url: '',
      headers: [],
      fields: [{ label: '', path: '', unit: '' }],
      verify_tls: true,
    },
    Renderer: CustomApiWidget,
    ConfigForm: CustomApiForm,
  }),
  defineWidget<SystemStatsWidgetConfig>({
    type: 'system_stats',
    icon: CpuChipIcon,
    polled: true,
    defaultConfig: { disk_path: '/' },
    Renderer: SystemStatsWidget,
    ConfigForm: SystemStatsForm,
  }),
  defineWidget<DockerContainersWidgetConfig>({
    type: 'docker_containers',
    icon: CubeIcon,
    polled: true,
    defaultConfig: { hide_stopped: false },
    Renderer: DockerContainersWidget,
    ConfigForm: DockerContainersForm,
  }),
  defineWidget<CalendarWidgetConfig>({
    type: 'calendar',
    icon: CalendarDaysIcon,
    polled: true,
    defaultConfig: { integrations: [], ical_urls: [], days: 14, verify_tls: true },
    Renderer: CalendarWidget,
    ConfigForm: CalendarForm,
  }),
  defineWidget<EmbedWidgetConfig>({
    type: 'iframe',
    icon: GlobeAltIcon,
    defaultConfig: { url: '' },
    Renderer: EmbedWidget,
    ConfigForm: EmbedForm,
  }),
  // Personal fork (docs/PERSONAL.md)
  defineWidget<FredWidgetConfig>({
    type: 'fred',
    icon: ChartBarIcon,
    polled: true,
    defaultConfig: { series: [{ id: 'DGS10', label: '' }], points: 90 },
    Renderer: FredWidget,
    ConfigForm: FredForm,
  }),
  defineWidget<ActionWidgetConfig>({
    type: 'action',
    icon: BoltIcon,
    defaultConfig: { action: '', label: '' },
    Renderer: ActionWidget,
    ConfigForm: ActionForm,
  }),
]

export const widgetRegistry: Record<string, WidgetDefinition> = Object.fromEntries(
  definitions.map((definition) => [definition.type, definition])
)

export function getWidgetDefinition(type: string): WidgetDefinition | undefined {
  return widgetRegistry[type]
}

// Stored config with defaults for any field it lacks
export function widgetConfig(definition: WidgetDefinition, widget: Widget) {
  return { ...definition.defaultConfig, ...widget.config }
}
