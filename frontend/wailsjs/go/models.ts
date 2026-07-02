export namespace main {
	
	export class PatcherStatus {
	    state: string;
	    message: string;
	    progress: number;
	    manifestUrl: string;
	    gameDir: string;
	    version: string;
	    buildVersion: string;
	    serverName: string;
	    totalFiles: number;
	    requiredFiles: number;
	    deleteFiles: number;
	    downloadBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new PatcherStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.message = source["message"];
	        this.progress = source["progress"];
	        this.manifestUrl = source["manifestUrl"];
	        this.gameDir = source["gameDir"];
	        this.version = source["version"];
	        this.buildVersion = source["buildVersion"];
	        this.serverName = source["serverName"];
	        this.totalFiles = source["totalFiles"];
	        this.requiredFiles = source["requiredFiles"];
	        this.deleteFiles = source["deleteFiles"];
	        this.downloadBytes = source["downloadBytes"];
	    }
	}
	export class Settings {
	    manifestUrl: string;
	    gameDir: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.manifestUrl = source["manifestUrl"];
	        this.gameDir = source["gameDir"];
	    }
	}

}

