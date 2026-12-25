import { Play } from "lucide-react"
import { useState } from "react"
import { useNavigate } from "react-router"
import { toast } from "sonner"
import type { Program } from "@/api/client"
import { useStartProgram } from "@/api/queries"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/ui/button"
import { replacesOriginals } from "@/lib/rules"

/** Starts a program and opens its run, asking first if it replaces original files. */
export function StartButton({ program }: { program: Program }) {
  const [asking, setAsking] = useState(false)
  const start = useStartProgram()
  const navigate = useNavigate()
  const go = () =>
    start.mutate(program.id, {
      onSuccess: ({ run_id }) => navigate(`/runs/${run_id}`),
      onError: (e) => toast.error(`${program.name || "Program"} did not start`, { description: e.message }),
    })
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        disabled={start.isPending}
        aria-label={`Start ${program.name || program.src}`}
        onClick={() => (replacesOriginals(program.rules) ? setAsking(true) : go())}
      >
        <Play aria-hidden />
        Start
      </Button>
      <Confirm
        open={asking}
        onOpenChange={setAsking}
        title={`Start ${program.name || "this program"}?`}
        action="Start and replace files"
        destructive
        onConfirm={go}
      >
        It replaces the original files in {program.src} with the transcoded versions. This can't be undone.
      </Confirm>
    </>
  )
}
