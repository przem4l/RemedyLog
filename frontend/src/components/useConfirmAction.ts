import { createElement, useState } from "react";

import { confirmActionCopy, type ConfirmActionId } from "../tickets/actions";
import { ConfirmDialog } from "./ConfirmDialog";

export function useConfirmAction(busy = false) {
  const [pending, setPending] = useState<{
    id: ConfirmActionId;
    run: () => void;
    count?: number;
  } | null>(null);

  return {
    request(id: ConfirmActionId, run: () => void, count?: number) {
      setPending({ id, run, count });
    },
    dialog: pending
      ? createElement(ConfirmDialog, {
          title: confirmActionCopy(pending.id, pending.count),
          busy,
          onConfirm: () => {
            const run = pending.run;
            setPending(null);
            run();
          },
          onCancel: () => setPending(null),
        })
      : null,
  };
}
