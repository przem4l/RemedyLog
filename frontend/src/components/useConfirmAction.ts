import { createElement, useState } from "react";

import { confirmActionCopy, type ConfirmActionId } from "../tickets/actions";
import { ConfirmDialog } from "./ConfirmDialog";

export function useConfirmAction(busy = false) {
  const [pending, setPending] = useState<{ id: ConfirmActionId; run: () => void } | null>(null);

  return {
    request(id: ConfirmActionId, run: () => void) {
      setPending({ id, run });
    },
    dialog: pending
      ? createElement(ConfirmDialog, {
          title: confirmActionCopy(pending.id),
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
