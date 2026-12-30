import { createFileRoute } from "@tanstack/react-router";
import { LadoMyTurnPage } from "../components/lado/LadoMyTurnPage";

export const Route = createFileRoute("/_shell/my-turn")({ component: LadoMyTurnPage });
