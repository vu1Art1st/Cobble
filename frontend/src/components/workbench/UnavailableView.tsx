import {Notice,PageHeader} from "./Primitives";
export function UnavailableView({title,detail}:{title:string;detail:string}){
 return <div className="page"><PageHeader title={title} description="Backend capability status"/><Notice tone="error"><strong>Not connected</strong><br/>{detail}</Notice></div>
}
