-- atlas:txmode none


-- Add value to enum type: "satusehat_event_type"
ALTER TYPE "satusehat_event_type" ADD VALUE 'location_create';
-- Add value to enum type: "satusehat_event_type"
ALTER TYPE "satusehat_event_type" ADD VALUE 'location_update';
-- Add value to enum type: "satusehat_event_type"
ALTER TYPE "satusehat_event_type" ADD VALUE 'location_inactivate';
-- Add value to enum type: "satusehat_queue_status"
ALTER TYPE "satusehat_queue_status" ADD VALUE 'cancelled';
