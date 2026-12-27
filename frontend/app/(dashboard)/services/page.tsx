'use client'

import { useState, useEffect, useRef } from 'react'
import Link from 'next/link'
import { PlusIcon } from '@heroicons/react/24/outline'
import {
  DndContext,
  closestCenter,
  DragEndEvent,
  DragStartEvent,
  DragOverlay,
  PointerSensor,
  TouchSensor,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import { SortableContext, rectSortingStrategy } from '@dnd-kit/sortable'
import { api } from '@/lib/api'
import { useConfigFile } from '@/hooks/useConfigFile'
import { canEdit } from '@/lib/config-file'
import type { Service, Group, Widget } from '@/types'
import { DraggableServiceManagementCard } from '@/components/DraggableServiceManagementCard'
import { ServiceManagementCardPresentation } from '@/components/ServiceManagementCardPresentation'
import DiscoveredTray from '@/components/DiscoveredTray'
import { buildGroupMonitoringMap, isServiceEffectivelyMonitored } from '@/lib/monitoring'
import { useRemembered } from '@/lib/page-memory'
import { mergeTiles, reorderTiles, splitTiles, tileKey, toTilePositions } from '@/lib/tiles'

export default function ServicesPage() {
  const readOnly = !canEdit(useConfigFile())
  const [services, setServices, known] = useRemembered<Service[]>('services-page', [])
  const [groups, setGroups] = useRemembered<Group[]>('services-page-groups', [])
  // Widgets are not shown here, but share positions with services, so the
  // order can only be saved once both are loaded; null: not known yet
  const [widgets, setWidgets] = useState<Widget[]>([])
  const [tilesLoaded, setTilesLoaded] = useState<boolean | null>(null)
  const [isLoading, setIsLoading] = useState(!known)
  const [error, setError] = useState('')
  const [activeId, setActiveId] = useState<string | null>(null)

  // Configure sensors for both mouse/touch input
  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: {
        distance: 8, // 8px movement required before drag starts
      },
    }),
    useSensor(TouchSensor, {
      activationConstraint: {
        delay: 150, // 150ms press before drag starts on touch (shorter delay)
        tolerance: 5, // 5px movement tolerance
      },
    })
  )

  const load = useRef<Promise<void>>(undefined)
  useEffect(() => {
    load.current = fetchServices()
  }, [])

  const fetchServices = async () => {
    setError('')

    try {
      // allSettled (vs Promise.all): groups are only used to derive monitoring
      // state, so a groups failure must not abort the services render.
      const [servicesSettled, groupsSettled, widgetsSettled] = await Promise.allSettled([
        api.getServices(),
        api.getGroups(),
        api.getWidgets(),
      ])

      if (servicesSettled.status === 'fulfilled') {
        const servicesResponse = servicesSettled.value
        if (servicesResponse.error) {
          setError(servicesResponse.error.message)
        } else if (servicesResponse.data) {
          setServices(servicesResponse.data)
        }
      } else {
        console.error('Failed to fetch services:', servicesSettled.reason)
        setError('Unable to load services. Please try again.')
      }

      if (groupsSettled.status === 'fulfilled' && groupsSettled.value.data) {
        setGroups(groupsSettled.value.data)
      } else if (groupsSettled.status === 'rejected') {
        console.error('Failed to fetch groups:', groupsSettled.reason)
      }

      if (widgetsSettled.status === 'fulfilled' && widgetsSettled.value.data) {
        setWidgets(widgetsSettled.value.data)
      } else {
        console.error('Failed to fetch widgets:', widgetsSettled)
      }
      setTilesLoaded(
        [servicesSettled, widgetsSettled].every((r) => r.status === 'fulfilled' && !!r.value.data)
      )
    } catch (error) {
      console.error('Failed to fetch services:', error)
      const message =
        error instanceof Error ? error.message : 'Unable to load services. Please try again.'
      setError(message)
    } finally {
      setIsLoading(false)
    }
  }

  const handleDelete = async (id: string, name: string) => {
    if (!confirm(`Are you sure you want to delete "${name}"?`)) {
      return
    }

    try {
      // A load under way would bring the service back
      await load.current
      const response = await api.deleteService(id)

      if (response.error) {
        alert(`Failed to delete service: ${response.error.message}`)
      } else {
        // Remove from list
        setServices((prev) => prev.filter((s) => s.id !== id))
      }
    } catch (error) {
      console.error('Failed to delete service:', error)
      const message =
        error instanceof Error ? error.message : 'Unable to delete service. Please try again.'
      alert(`Failed to delete service: ${message}`)
    }
  }

  const handleDragStart = (event: DragStartEvent) => {
    setActiveId(event.active.id as string)
  }

  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event

    setActiveId(null)

    if (!over || active.id === over.id || tilesLoaded === null) {
      return
    }

    if (!tilesLoaded) {
      setError('Widgets could not be loaded, so the new order cannot be saved. Reload the page.')
      return
    }

    // Move among the services; widgets keep their places in the shared order
    const all = mergeTiles(services, widgets)
    const reordered = reorderTiles(
      all,
      all.filter((t) => t.kind === 'service'),
      tileKey({ kind: 'service', id: String(active.id) }),
      tileKey({ kind: 'service', id: String(over.id) })
    )
    if (!reordered) {
      return
    }

    // Optimistically update UI
    const previousServices = services
    const previousWidgets = widgets
    const next = splitTiles(reordered)
    setServices(next.services)
    setWidgets(next.widgets)

    try {
      const response = await api.reorderTiles({ tiles: toTilePositions(reordered) })

      if (response.error) {
        console.error('Failed to save order:', response.error.message || response.error)
        // Revert on error
        setServices(previousServices)
        setWidgets(previousWidgets)
      }
    } catch (error) {
      console.error('Failed to save order:', error)
      // Revert on error
      setServices(previousServices)
      setWidgets(previousWidgets)
    }
  }

  const handleDragCancel = () => {
    setActiveId(null)
  }

  if (isLoading) {
    return (
      <div className="animate-appear-late flex min-h-96 items-center justify-center">
        <div className="wallpaper-panel text-center">
          <div className="border-primary mx-auto mb-4 h-12 w-12 animate-spin rounded-full border-t-2 border-b-2"></div>
          <p className="text-text-secondary">Loading services...</p>
        </div>
      </div>
    )
  }

  const activeService = services.find((s) => s.id === activeId)
  const groupMonitoringMap = buildGroupMonitoringMap(groups)

  return (
    <div>
      {/* Page header */}
      <div className="mb-6 flex items-center justify-between">
        <div className="wallpaper-panel">
          <h1 className="text-text-primary text-3xl font-bold">Services</h1>
          <p className="text-text-secondary mt-1">Manage your homelab services</p>
        </div>
        {!readOnly && (
          <Link
            href="/services/new"
            className="bg-primary hover:bg-primary-hover inline-flex items-center rounded-md px-4 py-2 text-sm font-medium text-white transition-colors"
          >
            <PlusIcon className="mr-2 h-4 w-4" />
            Add Service
          </Link>
        )}
      </div>

      {/* Error message */}
      {error && (
        <div
          className="mb-4 rounded-lg border p-3 text-sm"
          style={{
            backgroundColor: 'var(--color-error)',
            borderColor: 'var(--color-error)',
            color: 'white',
            opacity: 0.9,
          }}
        >
          {error}
        </div>
      )}

      {!readOnly && (
        <DiscoveredTray
          onAdded={async (service) => {
            // A load under way may not have the service yet, and would drop it
            await load.current
            setServices((prev) => [...prev.filter((s) => s.id !== service.id), service])
          }}
        />
      )}

      {/* Services grid */}
      {services.length === 0 ? (
        <div className="glass-card border-card-border flex flex-col items-center justify-center rounded-lg border p-12 text-center">
          <div className="text-text-muted mb-4 text-6xl">🔗</div>
          <h3 className="text-text-primary mb-2 text-xl font-semibold">No services yet</h3>
          <p className="text-text-secondary mb-6 max-w-md">
            Get started by adding your first service. Services can be websites, apps, or any URL you
            want to monitor.
          </p>
          {!readOnly && (
            <Link
              href="/services/new"
              className="bg-primary hover:bg-primary-hover inline-flex items-center rounded-md px-4 py-2 text-sm font-medium text-white transition-colors"
            >
              <PlusIcon className="mr-2 h-4 w-4" />
              Add Your First Service
            </Link>
          )}
        </div>
      ) : (
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          onDragStart={handleDragStart}
          onDragEnd={handleDragEnd}
          onDragCancel={handleDragCancel}
        >
          <SortableContext items={services.map((s) => s.id)} strategy={rectSortingStrategy}>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {services.map((service) => (
                <DraggableServiceManagementCard
                  key={service.id}
                  service={service}
                  onDelete={handleDelete}
                  isMonitored={isServiceEffectivelyMonitored(service, groupMonitoringMap)}
                  readOnly={readOnly}
                />
              ))}
            </div>
          </SortableContext>

          <DragOverlay>
            {activeService ? (
              <ServiceManagementCardPresentation
                service={activeService}
                onDelete={handleDelete}
                style={{ opacity: 0.5 }}
                isMonitored={isServiceEffectivelyMonitored(activeService, groupMonitoringMap)}
              />
            ) : null}
          </DragOverlay>
        </DndContext>
      )}
    </div>
  )
}
