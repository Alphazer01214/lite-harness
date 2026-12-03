import "/platform/ui/tokens.js";
import "./shell/app.js";
import { bridge } from "./bridge/instance.js";
import { installFacade } from "./bridge/facade.js";

installFacade(bridge);
bridge.connect();
