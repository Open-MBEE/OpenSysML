package Views {
    view def SystemView;
    view vehicleView : SystemView {
        expose VehicleModel;
        expose VehicleModel::*;
        expose VehicleModel::**;
        expose VehicleModel::*::**;
        expose VehicleModel::**[@SysML::PartUsage];
        expose VehicleModel::vehicle {
            doc /* the vehicle under review */
            @Reviewed;
        }
        expose VehicleModel::**[@SysML::PartUsage] { }
    }
    private import VehicleModel::*;
}
